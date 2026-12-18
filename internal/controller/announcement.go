package controller

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	v1 "github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
	"github.com/EduIDE/EduIDE-control-plane/internal/agentapi"
	"github.com/EduIDE/EduIDE-control-plane/internal/claim"
)

const (
	// announcementRetention is how long an announcement stays after endsAt.
	announcementRetention = 7 * 24 * time.Hour
	// announcementLead is how long before an event the start notice may already go out.
	announcementLead = 24 * time.Hour
	// announcementSoon is how long before an event the "soon" notice goes out.
	announcementSoon = 30 * time.Minute
	// maxAnnouncementKeys is how many sent keys a session remembers.
	maxAnnouncementKeys = 64
)

// announcementReconciler sends the notices of ide announcements to running sessions (ADR 0025).
type announcementReconciler struct {
	*deps
}

// announcementWindows are the periods in which the two triggers fire. Each is [from, to).
// The soon window is empty (zero) without an event window and lies inside the start window.
type announcementWindows struct {
	startFrom, startTo, soonFrom, soonTo time.Time
	// readyFrom is the earliest ready time of a session that gets the start notice (D7); zero means any.
	readyFrom time.Time
}

func windowsOf(sp *v1.AnnouncementSpec) announcementWindows {
	w := announcementWindows{startFrom: sp.StartsAt.Time, startTo: sp.EndsAt.Time}
	if sp.EventStartsAt == nil || sp.EventEndsAt == nil {
		return w
	}
	evStart, evEnd := sp.EventStartsAt.Time, sp.EventEndsAt.Time
	w.startFrom = laterOf(sp.StartsAt.Time, evStart.Add(-announcementLead))
	w.startTo = earlierOf(sp.EndsAt.Time, evEnd)
	w.readyFrom = evStart.Add(-announcementLead)
	w.soonFrom = laterOf(sp.StartsAt.Time, evStart.Add(-announcementSoon))
	w.soonTo = w.startTo
	return w
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlierOf(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func within(now, from, to time.Time) bool { return !now.Before(from) && now.Before(to) }

func (w announcementWindows) start(now time.Time) bool { return within(now, w.startFrom, w.startTo) }

// startsFor tells whether the start notice goes to this session: with an event window only to sessions
// that became Ready in the 24 h before the event or during it, the others get the soon notice only.
func (w announcementWindows) startsFor(s *v1.IDESession) bool {
	if w.readyFrom.IsZero() {
		return true
	}
	t := s.Status.Timestamps.Ready
	return t != nil && !t.Time.Before(w.readyFrom)
}

func (w announcementWindows) soon(now time.Time) bool {
	return !w.soonFrom.IsZero() && within(now, w.soonFrom, w.soonTo)
}

// next is the first boundary after now, or the zero time.
func (w announcementWindows) next(now time.Time, endsAt time.Time) time.Time {
	var out time.Time
	for _, t := range []time.Time{w.startFrom, w.startTo, w.soonFrom, w.soonTo, endsAt.Add(announcementRetention)} {
		if t.After(now) && (out.IsZero() || t.Before(out)) {
			out = t
		}
	}
	return out
}

func (r *announcementReconciler) setup(mgr ctrl.Manager) error {
	// A session that becomes Ready while a window is open must get its notice at once.
	bySession := handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, o client.Object) []reconcile.Request {
		var l v1.AnnouncementList
		if r.List(ctx, &l, client.InNamespace(o.GetNamespace())) != nil {
			return nil
		}
		now := r.clock.Now()
		var out []reconcile.Request
		for i := range l.Items {
			a := &l.Items[i]
			if w := windowsOf(&a.Spec); a.Spec.IDE && (w.start(now) || w.soon(now)) {
				out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(a)})
			}
		}
		return out
	})
	// One worker: two announcements patch the same annotation of a session.
	return ctrl.NewControllerManagedBy(mgr).Named("announcement").
		For(&v1.Announcement{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&v1.IDESession{}, bySession).
		WithOptions(opts(1)).Complete(r)
}

func (r *announcementReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	a := &v1.Announcement{}
	if err := r.Get(ctx, req.NamespacedName, a); err != nil || a.DeletionTimestamp != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	now := r.clock.Now()
	if !now.Before(a.Spec.EndsAt.Add(announcementRetention)) {
		return ctrl.Result{}, client.IgnoreNotFound(r.Delete(ctx, a))
	}
	w := windowsOf(&a.Spec)
	res := ctrl.Result{}
	if next := w.next(now, a.Spec.EndsAt.Time); !next.IsZero() {
		res.RequeueAfter = next.Sub(now) + 100*time.Millisecond
	}
	if !a.Spec.IDE {
		return res, nil
	}
	id := fmt.Sprintf("%s.%d", a.Name, a.Spec.Revision)
	var sessions v1.IDESessionList
	if err := r.List(ctx, &sessions, client.InNamespace(a.Namespace)); err != nil {
		return ctrl.Result{}, err
	}
	var all v1.AnnouncementList
	if err := r.List(ctx, &all, client.InNamespace(a.Namespace)); err != nil {
		return ctrl.Result{}, err
	}
	live := map[string]bool{id: true}
	for i := range all.Items {
		live[fmt.Sprintf("%s.%d", all.Items[i].Name, all.Items[i].Spec.Revision)] = true
	}
	var firstErr error
	sentTo := int32(0)
	start, soon := w.start(now), w.soon(now)
	for i := range sessions.Items {
		s := &sessions.Items[i]
		if sendStart := start && w.startsFor(s); sendStart || soon {
			if err := r.notify(ctx, a, s, id, sendStart, soon, live); err != nil {
				slog.WarnContext(ctx, "cannot send the announcement to a session", "announcement", a.Name, "session", s.Name, "error", err.Error())
				if firstErr == nil {
					firstErr = err
				}
			}
		}
		if sentBefore(s, id) {
			sentTo++
		}
	}
	if err := r.countSent(ctx, a, sentTo); err != nil && firstErr == nil {
		firstErr = err
	}
	if firstErr != nil {
		return ctrl.Result{}, firstErr
	}
	return res, nil
}

// notify sends what is due to one session and records it. The cache can lag behind the annotation this
// reconciler wrote, so the session is read again from the API server before anything goes out.
func (r *announcementReconciler) notify(ctx context.Context, a *v1.Announcement, s *v1.IDESession, id string, start, soon bool, live map[string]bool) error {
	if s.DeletionTimestamp != nil || s.Status.Phase != v1.SessionReady || s.Status.PodName == "" {
		return nil
	}
	if !dueKeys(sentKeys(s), id, start, soon).any() {
		return nil
	}
	fresh := &v1.IDESession{}
	if err := r.reader.Get(ctx, client.ObjectKeyFromObject(s), fresh); err != nil {
		return client.IgnoreNotFound(err)
	}
	due := dueKeys(sentKeys(fresh), id, start, soon)
	if !due.any() {
		// keep the cached object in step for the count
		s.Annotations = fresh.Annotations
		return nil
	}
	pod := &corev1.Pod{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: s.Status.PodName}, pod); err != nil {
		return client.IgnoreNotFound(err)
	}
	if !claim.Usable(pod) {
		return nil
	}
	url, token, err := r.agentTarget(ctx, pod)
	if err != nil {
		return err
	}
	// The notice id equals the bookkeeping key, so the extension tells the two triggers apart.
	noticeID := id + ":start"
	if due.soon {
		noticeID = id + ":soon"
	}
	n := agentapi.Notice{Kind: agentapi.Info, Message: a.Spec.Message, Id: &noticeID}
	if a.Spec.Link != "" {
		n.Link = &a.Spec.Link
	}
	if a.Spec.EventStartsAt != nil && a.Spec.EventEndsAt != nil {
		n.EventStartsAt, n.EventEndsAt = &a.Spec.EventStartsAt.Time, &a.Spec.EventEndsAt.Time
	}
	cctx, cancel := context.WithTimeout(ctx, pollBudget)
	err = r.agent.Notify(cctx, url, token, n)
	cancel()
	if err != nil {
		return err
	}
	// Drop keys of deleted announcements and old revisions first, so they cannot push live keys out.
	keys := slices.DeleteFunc(sentKeys(fresh), func(k string) bool { return !live[keyID(k)] })
	keys = append(keys, due.keys(id)...)
	if len(keys) > maxAnnouncementKeys {
		keys = keys[len(keys)-maxAnnouncementKeys:]
	}
	orig := fresh.DeepCopy()
	if fresh.Annotations == nil {
		fresh.Annotations = map[string]string{}
	}
	fresh.Annotations[v1.AnnotationAnnouncementsSent] = strings.Join(keys, ",")
	if err := r.Patch(ctx, fresh, client.MergeFrom(orig), client.FieldOwner(fieldManager)); err != nil {
		return client.IgnoreNotFound(err)
	}
	s.Annotations = fresh.Annotations
	slog.InfoContext(ctx, "announcement sent", "announcement", a.Name, "id", id, "session", s.Name, "keys", strings.Join(due.keys(id), ","))
	return nil
}

// due is what one session still has to get: the start notice, the soon notice, or one notice for both.
type due struct{ start, soon bool }

func (d due) any() bool { return d.start || d.soon }

func (d due) keys(id string) []string {
	var out []string
	if d.start {
		out = append(out, id+":start")
	}
	if d.soon {
		out = append(out, id+":soon")
	}
	return out
}

// dueKeys decides what a session still gets. Both triggers due at once make one notice that records both keys.
func dueKeys(sent []string, id string, start, soon bool) due {
	return due{start: start && !slices.Contains(sent, id+":start"), soon: soon && !slices.Contains(sent, id+":soon")}
}

// keyID strips the trigger suffix of a bookkeeping key.
func keyID(k string) string {
	if i := strings.LastIndex(k, ":"); i >= 0 {
		return k[:i]
	}
	return k
}

func sentKeys(s *v1.IDESession) []string {
	v := s.Annotations[v1.AnnotationAnnouncementsSent]
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

func sentBefore(s *v1.IDESession, id string) bool {
	return slices.ContainsFunc(sentKeys(s), func(k string) bool { return strings.HasPrefix(k, id+":") })
}

// countSent writes status.sentTo when it changed.
func (r *announcementReconciler) countSent(ctx context.Context, a *v1.Announcement, n int32) error {
	if a.Status.SentTo == n {
		return nil
	}
	orig := a.DeepCopy()
	a.Status.SentTo = n
	return client.IgnoreNotFound(r.Status().Patch(ctx, a, client.MergeFrom(orig), client.FieldOwner(fieldManager)))
}
