package httpapi

// Admin announcements (U19, ADR 0025): the first writing admin routes. The admin routes read the API server
// directly, so they see their own writes; the public status reads the cache. Admins appear by name
// here (ADR 0025); everywhere else users stay ownerHash.

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
)

const (
	maxAnnouncements    = 20
	maxAnnouncementSpan = 30 * 24 * time.Hour
)

// announcementLink mirrors the CRD pattern: lowercase http or https, a host, no credentials, no whitespace.
var announcementLink = regexp.MustCompile(`^https?://[^\s@/?#]+([/?#]\S*)?$`)

// announcements lists all Announcements of the namespace, ordered by startsAt, then name.
func (s *Server) announcements(ctx context.Context, r client.Reader) ([]v1alpha1.Announcement, error) {
	var l v1alpha1.AnnouncementList
	if err := r.List(ctx, &l, client.InNamespace(s.cfg.Namespace)); err != nil {
		return nil, err
	}
	items := slices.DeleteFunc(l.Items, func(a v1alpha1.Announcement) bool { return a.DeletionTimestamp != nil })
	slices.SortFunc(items, func(a, b v1alpha1.Announcement) int {
		if c := a.Spec.StartsAt.Compare(b.Spec.StartsAt.Time); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return items, nil
}

func optTime(t *metav1.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func toAdminAnnouncement(a *v1alpha1.Announcement) AdminAnnouncement {
	out := AdminAnnouncement{
		Name: a.Name, Message: a.Spec.Message, Link: emptyToNil(a.Spec.Link), Ide: a.Spec.IDE, Revision: int(a.Spec.Revision),
		StartsAt: a.Spec.StartsAt.UTC(), EndsAt: a.Spec.EndsAt.UTC(),
		EventStartsAt: optTime(a.Spec.EventStartsAt), EventEndsAt: optTime(a.Spec.EventEndsAt), SentTo: int(a.Status.SentTo),
	}
	for _, p := range []struct {
		in  *v1alpha1.AnnouncementAuthor
		out **AnnouncementAuthor
	}{{a.Status.CreatedBy, &out.CreatedBy}, {a.Status.UpdatedBy, &out.UpdatedBy}} {
		if p.in != nil {
			*p.out = &AnnouncementAuthor{Name: p.in.Name, At: p.in.At.UTC()}
		}
	}
	return out
}

// announcementFields is the writable part shared by create and update.
type announcementFields struct {
	message, link              string
	startsAt, endsAt           time.Time
	eventStartsAt, eventEndsAt *time.Time
	ide                        bool
}

// validateAnnouncement mirrors the CEL rules and markers of the CRD with a message that names the field.
func validateAnnouncement(f announcementFields) *apiError {
	bad := func(format string, args ...any) *apiError {
		return problem(CodeInvalidInput, fmt.Sprintf(format, args...))
	}
	if n := utf8.RuneCountInString(f.message); n < 1 || n > 1024 {
		return bad("message must have 1 to 1024 characters")
	}
	if strings.IndexFunc(f.message, func(r rune) bool { return (r < 0x20 && r != '\n') || r == 0x7f }) >= 0 {
		return bad("message must not contain control characters other than newline")
	}
	if strings.TrimSpace(f.message) == "" {
		return bad("message must not be blank")
	}
	if strings.ContainsFunc(f.message, func(r rune) bool {
		return r == 0x061c || r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
	}) {
		return bad("message must not contain bidirectional control characters")
	}
	// IDEs render notices as Markdown: a link text could name another site than its target.
	if strings.Contains(f.message, "](") {
		return bad("message must not contain a Markdown link, use the link field")
	}
	if f.link != "" && (utf8.RuneCountInString(f.link) > 2048 || !announcementLink.MatchString(f.link) || strings.ContainsFunc(f.link, unicode.IsSpace)) {
		return bad("link must be an http or https URL with a host, without credentials, at most 2048 characters")
	}
	if !f.endsAt.After(f.startsAt) {
		return bad("endsAt must be after startsAt")
	}
	if f.endsAt.Sub(f.startsAt) > maxAnnouncementSpan {
		return bad("endsAt must be at most 30 days after startsAt")
	}
	if (f.eventStartsAt == nil) != (f.eventEndsAt == nil) {
		return bad("eventStartsAt and eventEndsAt go together")
	}
	if f.eventStartsAt != nil {
		if !f.eventEndsAt.After(*f.eventStartsAt) {
			return bad("eventEndsAt must be after eventStartsAt")
		}
		if f.eventStartsAt.After(f.endsAt) {
			return bad("eventStartsAt must not be after endsAt")
		}
	}
	return nil
}

func sec(t time.Time) time.Time { return t.UTC().Truncate(time.Second) } // the API server stores seconds

func secPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := sec(*t)
	return &v
}

func fieldsOf(message string, link *string, startsAt, endsAt time.Time, evS, evE *time.Time, ide *bool) announcementFields {
	f := announcementFields{message: message, startsAt: sec(startsAt), endsAt: sec(endsAt), eventStartsAt: secPtr(evS), eventEndsAt: secPtr(evE)}
	if link != nil {
		f.link = *link
	}
	f.ide = ide != nil && *ide
	return f
}

func (f announcementFields) apply(sp *v1alpha1.AnnouncementSpec) {
	sp.Message, sp.Link, sp.IDE = f.message, f.link, f.ide
	sp.StartsAt, sp.EndsAt = metav1.NewTime(f.startsAt), metav1.NewTime(f.endsAt)
	sp.EventStartsAt, sp.EventEndsAt = nil, nil
	if f.eventStartsAt != nil {
		a, b := metav1.NewTime(*f.eventStartsAt), metav1.NewTime(*f.eventEndsAt)
		sp.EventStartsAt, sp.EventEndsAt = &a, &b
	}
}

// specDiff names the spec fields that differ: old and new for times, ide and link, only "changed" for message.
func specDiff(o, n *v1alpha1.AnnouncementSpec) []string {
	var d []string
	ts := func(t *metav1.Time) string {
		if t == nil {
			return "none"
		}
		return t.UTC().Format(time.RFC3339)
	}
	if o.Message != n.Message {
		d = append(d, "message: changed")
	}
	if o.Link != n.Link {
		d = append(d, fmt.Sprintf("link: %q -> %q", o.Link, n.Link))
	}
	for _, t := range []struct {
		name     string
		old, new *metav1.Time
	}{{"startsAt", &o.StartsAt, &n.StartsAt}, {"endsAt", &o.EndsAt, &n.EndsAt}, {"eventStartsAt", o.EventStartsAt, n.EventStartsAt}, {"eventEndsAt", o.EventEndsAt, n.EventEndsAt}} {
		if ts(t.old) != ts(t.new) {
			d = append(d, fmt.Sprintf("%s: %s -> %s", t.name, ts(t.old), ts(t.new)))
		}
	}
	if o.IDE != n.IDE {
		d = append(d, fmt.Sprintf("ide: %t -> %t", o.IDE, n.IDE))
	}
	return d
}

// auditAnnouncement is the one log line per write (D13). The service has no event recorder, so there is no
// Kubernetes Event; status.createdBy and status.updatedBy keep the last actor on the object.
func auditAnnouncement(action string, a *v1alpha1.Announcement, admin string, changes []string) {
	attrs := []any{"action", action, "name", a.Name, "revision", a.Spec.Revision, "admin", admin}
	if action == "update" {
		attrs = append(attrs, "changed", changes)
	}
	slog.Info("announcement written", attrs...)
}

func (s *Server) ListAdminAnnouncements(w http.ResponseWriter, r *http.Request) {
	items, err := s.announcements(r.Context(), s.w) // direct, so the panel sees its own write
	if err != nil {
		writeProblem(w, internalError(err))
		return
	}
	out := make([]AdminAnnouncement, 0, len(items))
	for i := range items {
		out = append(out, toAdminAnnouncement(&items[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateAdminAnnouncement(w http.ResponseWriter, r *http.Request) {
	var in AnnouncementInput
	if perr := decodeJSON(r.Body, &in); perr != nil {
		writeProblem(w, perr)
		return
	}
	f := fieldsOf(in.Message, in.Link, in.StartsAt, in.EndsAt, in.EventStartsAt, in.EventEndsAt, in.Ide)
	if perr := validateAnnouncement(f); perr != nil {
		writeProblem(w, perr)
		return
	}
	ctx := r.Context()
	existing, err := s.announcements(ctx, s.w)
	if err != nil {
		writeProblem(w, internalError(err))
		return
	}
	// Concurrent creates pass this check together; the ResourceQuota of the chart is the hard limit.
	limit := problem(CodeAnnouncementLimit, fmt.Sprintf("at most %d announcements can exist, delete one first", maxAnnouncements))
	if len(existing) >= maxAnnouncements {
		writeProblem(w, limit)
		return
	}
	admin := user(r).Owner
	a := &v1alpha1.Announcement{ObjectMeta: metav1.ObjectMeta{GenerateName: "ann-", Namespace: s.cfg.Namespace}}
	f.apply(&a.Spec)
	a.Spec.Revision = 1
	if err := s.w.Create(ctx, a); err != nil {
		if apierrors.IsForbidden(err) && strings.Contains(err.Error(), "exceeded quota") {
			writeProblem(w, limit)
			return
		}
		writeProblem(w, internalError(err))
		return
	}
	// The object exists now, so a failed audit write must not turn into a 500 the admin would retry.
	by := &v1alpha1.AnnouncementAuthor{Name: admin, At: metav1.NewTime(s.now())}
	base := a.DeepCopy()
	a.Status.CreatedBy, a.Status.UpdatedBy = by, by
	if err := s.w.Status().Patch(ctx, a, client.MergeFrom(base)); err != nil {
		slog.Error("cannot write the author of a new announcement", "name", a.Name, "admin", admin, "error", err.Error())
	}
	auditAnnouncement("create", a, admin, nil)
	writeJSON(w, http.StatusCreated, toAdminAnnouncement(a))
}

func (s *Server) UpdateAdminAnnouncement(w http.ResponseWriter, r *http.Request, name Name) {
	var in AnnouncementUpdate
	if perr := decodeJSON(r.Body, &in); perr != nil {
		writeProblem(w, perr)
		return
	}
	f := fieldsOf(in.Message, in.Link, in.StartsAt, in.EndsAt, in.EventStartsAt, in.EventEndsAt, in.Ide)
	if perr := validateAnnouncement(f); perr != nil {
		writeProblem(w, perr)
		return
	}
	admin := user(r).Owner
	var a v1alpha1.Announcement
	var first *v1alpha1.AnnouncementSpec // the spec of the first read, for the audit diff
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := s.w.Get(r.Context(), client.ObjectKey{Namespace: s.cfg.Namespace, Name: name}, &a); err != nil {
			return err
		}
		if first == nil {
			first = a.Spec.DeepCopy()
		}
		rev := a.Spec.Revision // from the fresh read, so a concurrent showAsNew is never rolled back
		f.apply(&a.Spec)
		a.Spec.Revision = rev
		if in.ShowAsNew != nil && *in.ShowAsNew {
			a.Spec.Revision++
		}
		return s.w.Update(r.Context(), &a)
	})
	switch {
	case apierrors.IsNotFound(err):
		writeProblem(w, problem(CodeNotFound, "no such announcement"))
		return
	case err != nil:
		writeProblem(w, internalError(err))
		return
	}
	// The operator patches the status as well, so write the author with a merge patch that cannot conflict.
	base := a.DeepCopy()
	a.Status.UpdatedBy = &v1alpha1.AnnouncementAuthor{Name: admin, At: metav1.NewTime(s.now())}
	if err := s.w.Status().Patch(r.Context(), &a, client.MergeFrom(base)); err != nil {
		slog.Error("cannot write the author of an updated announcement", "name", a.Name, "admin", admin, "error", err.Error())
	}
	auditAnnouncement("update", &a, admin, specDiff(first, &a.Spec))
	writeJSON(w, http.StatusOK, toAdminAnnouncement(&a))
}

func (s *Server) DeleteAdminAnnouncement(w http.ResponseWriter, r *http.Request, name Name) {
	a := &v1alpha1.Announcement{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.cfg.Namespace}}
	if err := s.w.Get(r.Context(), client.ObjectKeyFromObject(a), a); err != nil {
		if apierrors.IsNotFound(err) {
			writeProblem(w, problem(CodeNotFound, "no such announcement"))
			return
		}
		writeProblem(w, internalError(err))
		return
	}
	if err := s.w.Delete(r.Context(), a); err != nil && !apierrors.IsNotFound(err) {
		writeProblem(w, internalError(err))
		return
	}
	auditAnnouncement("delete", a, user(r).Owner, nil)
	w.WriteHeader(http.StatusNoContent)
}
