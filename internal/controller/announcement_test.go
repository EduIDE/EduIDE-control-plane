package controller

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1 "github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
	"github.com/EduIDE/EduIDE-control-plane/internal/agentapi"
)

func TestAnnouncementWindows(t *testing.T) {
	at := func(h float64) metav1.Time {
		return metav1.NewTime(time.Unix(0, 0).Add(time.Duration(h * float64(time.Hour))))
	}
	ev := func(a, b float64) (*metav1.Time, *metav1.Time) { x, y := at(a), at(b); return &x, &y }
	es, ee := ev(100, 102)
	cases := []struct {
		name       string
		spec       v1.AnnouncementSpec
		now        float64
		start, soo bool
	}{
		{"plain, before", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(20)}, 9.9, false, false},
		{"plain, inside", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(20)}, 10, true, false},
		{"plain, end excluded", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(20)}, 20, false, false},
		{"event, before the 24 h", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee}, 75.9, false, false},
		{"event, 24 h before", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee}, 76, true, false},
		{"event, 30 min before", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee}, 99.5, true, true},
		{"event, 31 min before", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee}, 99.4, true, false},
		{"event, during", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee}, 101, true, true},
		{"event, over", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee}, 102, false, false},
		{"event, display window starts late", v1.AnnouncementSpec{StartsAt: at(99.9), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee}, 99.8, false, false},
		{"event, display window ends first", v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(101), EventStartsAt: es, EventEndsAt: ee}, 101, false, false},
	}
	for _, c := range cases {
		w := windowsOf(&c.spec)
		now := at(c.now).Time
		if w.start(now) != c.start || w.soon(now) != c.soo {
			t.Errorf("%s: start %v soon %v, want %v %v", c.name, w.start(now), w.soon(now), c.start, c.soo)
		}
	}
	w := windowsOf(&v1.AnnouncementSpec{StartsAt: at(10), EndsAt: at(110), EventStartsAt: es, EventEndsAt: ee})
	if got, want := w.next(at(76).Time, at(110).Time), at(99.5).Time; !got.Equal(want) {
		t.Errorf("next after the 24 h: %v, want %v", got, want)
	}
	if got, want := w.next(at(200).Time, at(110).Time), at(110+7*24).Time; !got.Equal(want) {
		t.Errorf("next before the cleanup: %v, want %v", got, want)
	}
}

// readySession starts a session until it is Ready, so it is a target of announcements.
func readySession(t *testing.T, name string) {
	t.Helper()
	// TestColdStartCreatesInstance reads the first recorded token, so these tests must not leave theirs behind.
	t.Cleanup(func() { agent.set(func(a *fakeAgent) { a.tokens = nil }) })
	tm := newTemplate("tpl-ann")
	if err := k8s.Create(context.Background(), tm); err != nil && !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
	createSession(t, name, "tpl-ann")
	var st v1.IDESessionStatus
	eventually(t, "pod", func() bool { st = sessionStatus(name); return st.PodName != "" })
	setReady(t, st.PodName)
	eventually(t, "ready", func() bool { return sessionStatus(name).Phase == v1.SessionReady })
}

func annSessionGet(name string) *v1.IDESession {
	s := &v1.IDESession{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS}}
	_ = get(s)
	return s
}

func sentAnnotation(name string) string {
	return annSessionGet(name).Annotations[v1.AnnotationAnnouncementsSent]
}

func setSentAnnotation(t *testing.T, name, v string) {
	t.Helper()
	s := annSessionGet(name)
	orig := s.DeepCopy()
	if s.Annotations == nil {
		s.Annotations = map[string]string{}
	}
	s.Annotations[v1.AnnotationAnnouncementsSent] = v
	if err := k8s.Patch(context.Background(), s, client.MergeFrom(orig)); err != nil {
		t.Fatal(err)
	}
	// let the operator cache see it before the announcement exists
	eventually(t, "annotation visible", func() bool { return sentAnnotation(name) == v })
	time.Sleep(200 * time.Millisecond)
}

// noticesFor are the notices of this announcement id (notice ids are <id>:start or <id>:soon) that the agent of the session got.
func noticesFor(t *testing.T, session, id string) []agentapi.Notice {
	t.Helper()
	st := sessionStatus(session)
	sec := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: tokenName(st.Instance), Namespace: testNS}}
	if err := get(sec); err != nil {
		t.Fatal(err)
	}
	want := "Bearer " + string(sec.Data[v1.InstanceTokenKey])
	agent.mu.Lock()
	defer agent.mu.Unlock()
	var out []agentapi.Notice
	for i, n := range agent.notices {
		if n.Id != nil && strings.HasPrefix(*n.Id, id+":") && agent.noticeAuth[i] == want {
			out = append(out, n)
		}
	}
	return out
}

func newAnnouncement(t *testing.T, name string, mutate func(*v1.AnnouncementSpec)) *v1.Announcement {
	t.Helper()
	now := clk.Now()
	a := &v1.Announcement{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS},
		Spec: v1.AnnouncementSpec{
			Message: "Maintenance", StartsAt: metav1.NewTime(now.Add(-time.Hour)), EndsAt: metav1.NewTime(now.Add(2 * time.Hour)),
			IDE: true, Revision: 1,
		},
	}
	if mutate != nil {
		mutate(&a.Spec)
	}
	mustCreate(t, a)
	t.Cleanup(func() { _ = k8s.Delete(context.Background(), a) })
	return a
}

func mt(d time.Duration) *metav1.Time { x := metav1.NewTime(clk.Now().Add(d)); return &x }

func settle() { time.Sleep(600 * time.Millisecond) }

func TestAnnouncementStartWithoutEventWindow(t *testing.T) {
	requireEnv(t)
	readySession(t, "s-ann-plain")
	newAnnouncement(t, "ann-plain", func(s *v1.AnnouncementSpec) { s.Link = "https://status.example.org/x" })
	id := "ann-plain.1"
	eventually(t, "notice", func() bool { return len(noticesFor(t, "s-ann-plain", id)) == 1 })
	settle()
	got := noticesFor(t, "s-ann-plain", id)
	if len(got) != 1 {
		t.Fatalf("%d notices, want 1", len(got))
	}
	n := got[0]
	if n.Id == nil || *n.Id != id+":start" {
		t.Errorf("notice id %v, want %s:start", n.Id, id)
	}
	if n.Kind != agentapi.Info || n.Message != "Maintenance" || n.Link == nil || *n.Link != "https://status.example.org/x" ||
		n.At != nil || n.EventStartsAt != nil || n.EventEndsAt != nil {
		t.Errorf("notice: %+v", n)
	}
	if v := sentAnnotation("s-ann-plain"); v != id+":start" {
		t.Errorf("annotation %q", v)
	}
	eventually(t, "sentTo", func() bool {
		a := &v1.Announcement{ObjectMeta: metav1.ObjectMeta{Name: "ann-plain", Namespace: testNS}}
		_ = get(a)
		return a.Status.SentTo >= 1 && int(a.Status.SentTo) == sessionsWithKey(id)
	})
}

func sessionsWithKey(id string) int {
	var l v1.IDESessionList
	_ = k8s.List(context.Background(), &l, client.InNamespace(testNS))
	n := 0
	for i := range l.Items {
		if strings.Contains(l.Items[i].Annotations[v1.AnnotationAnnouncementsSent], id+":") {
			n++
		}
	}
	return n
}

func TestAnnouncementEventTriggers(t *testing.T) {
	requireEnv(t)
	cases := []struct {
		name     string
		from, to time.Duration // event window relative to now
		want     string        // annotation after, "" for nothing
	}{
		{"more than 24 h before", 48 * time.Hour, 49 * time.Hour, ""},
		{"in the 24 h before", 10 * time.Hour, 11 * time.Hour, "start"},
		{"30 min before sends one notice for both", 20 * time.Minute, time.Hour, "start,soon"},
		{"during the event sends one notice for both", -time.Hour, time.Hour, "start,soon"},
		{"event over", -2 * time.Hour, -time.Hour, ""},
	}
	for i, c := range cases {
		name := fmt.Sprintf("ann-ev-%d", i)
		sess := fmt.Sprintf("s-ann-ev-%d", i)
		readySession(t, sess)
		ann := newAnnouncement(t, name, func(s *v1.AnnouncementSpec) {
			s.EventStartsAt, s.EventEndsAt = mt(c.from), mt(c.to)
			s.EndsAt = *mt(max(c.to, time.Hour) + time.Hour)
		})
		id := name + ".1"
		want := ""
		if c.want != "" {
			parts := strings.Split(c.want, ",")
			for j := range parts {
				parts[j] = id + ":" + parts[j]
			}
			want = strings.Join(parts, ",")
			eventually(t, c.name, func() bool { return sentAnnotation(sess) == want })
		}
		settle()
		if got := sentAnnotation(sess); got != want {
			t.Errorf("%s: annotation %q, want %q", c.name, got, want)
		}
		wantN := 0
		if want != "" {
			wantN = 1
		}
		if n := len(noticesFor(t, sess, id)); n != wantN {
			t.Errorf("%s: %d notices, want %d", c.name, n, wantN)
		}
		if wantN == 1 {
			n := noticesFor(t, sess, id)[0]
			if n.EventStartsAt == nil || n.EventEndsAt == nil {
				t.Errorf("%s: event window missing: %+v", c.name, n)
			}
			wantID := id + ":start"
			if strings.Contains(c.want, "soon") {
				wantID = id + ":soon"
			}
			if *n.Id != wantID {
				t.Errorf("%s: notice id %s, want %s", c.name, *n.Id, wantID)
			}
		}
		// an open announcement would also reach the sessions of the next cases
		_ = k8s.Delete(context.Background(), ann)
	}
}

func TestAnnouncementSoonFollowsStart(t *testing.T) {
	requireEnv(t)
	readySession(t, "s-ann-follow")
	id := "ann-follow.1"
	// the start notice went out earlier; the event is 20 min away now
	setSentAnnotation(t, "s-ann-follow", id+":start")
	newAnnouncement(t, "ann-follow", func(s *v1.AnnouncementSpec) {
		s.EventStartsAt, s.EventEndsAt = mt(20*time.Minute), mt(time.Hour)
	})
	eventually(t, "soon", func() bool { return sentAnnotation("s-ann-follow") == id+":start,"+id+":soon" })
	settle()
	if n := len(noticesFor(t, "s-ann-follow", id)); n != 1 {
		t.Errorf("%d notices, want 1", n)
	}
}

func TestAnnouncementWithoutIDEFlagSendsNothing(t *testing.T) {
	requireEnv(t)
	readySession(t, "s-ann-off")
	newAnnouncement(t, "ann-off", func(s *v1.AnnouncementSpec) { s.IDE = false })
	settle()
	if n := len(noticesFor(t, "s-ann-off", "ann-off.1")); n != 0 || sentAnnotation("s-ann-off") != "" {
		t.Errorf("%d notices, annotation %q", n, sentAnnotation("s-ann-off"))
	}
}

func TestAnnouncementIsNotSentTwiceAfterARestart(t *testing.T) {
	requireEnv(t)
	readySession(t, "s-ann-restart")
	setSentAnnotation(t, "s-ann-restart", "ann-restart.1:start")
	newAnnouncement(t, "ann-restart", nil)
	settle()
	if n := len(noticesFor(t, "s-ann-restart", "ann-restart.1")); n != 0 {
		t.Errorf("%d notices, want none", n)
	}
}

func TestAnnouncementIsSentAgainAfterARevisionBump(t *testing.T) {
	requireEnv(t)
	readySession(t, "s-ann-rev")
	a := newAnnouncement(t, "ann-rev", nil)
	eventually(t, "first", func() bool { return len(noticesFor(t, "s-ann-rev", "ann-rev.1")) == 1 })
	eventually(t, "revision", func() bool {
		if get(a) != nil {
			return false
		}
		a.Spec.Revision = 2
		return k8s.Update(context.Background(), a) == nil
	})
	eventually(t, "second", func() bool { return len(noticesFor(t, "s-ann-rev", "ann-rev.2")) == 1 })
	settle()
	// the key of the old revision is dropped
	if v := sentAnnotation("s-ann-rev"); v != "ann-rev.2:start" {
		t.Errorf("annotation %q", v)
	}
	if n := len(noticesFor(t, "s-ann-rev", "ann-rev.1")); n != 1 {
		t.Errorf("revision 1 sent %d times", n)
	}
}

func TestAnnouncementDropsStaleKeysAndCapsAt64(t *testing.T) {
	requireEnv(t)
	readySession(t, "s-ann-cap")
	var keys []string
	for i := range 70 {
		keys = append(keys, fmt.Sprintf("old%d.1:start", i))
	}
	setSentAnnotation(t, "s-ann-cap", strings.Join(keys, ","))
	newAnnouncement(t, "ann-cap", nil)
	eventually(t, "annotation", func() bool { return sentAnnotation("s-ann-cap") == "ann-cap.1:start" })
}

// A session that was Ready before the start window opened gets only the soon notice (D7).
func TestAnnouncementEventStartNoticeOnlyForSessionsReadyInTheWindow(t *testing.T) {
	requireEnv(t)
	for i, c := range []struct {
		from time.Duration
		want string
	}{{10 * time.Hour, ""}, {20 * time.Minute, ":soon"}} {
		sess := fmt.Sprintf("s-ann-early-%d", i)
		readySession(t, sess)
		s := annSessionGet(sess)
		orig := s.DeepCopy()
		s.Status.Timestamps.Ready = mt(-30 * time.Hour)
		if err := k8s.Status().Patch(context.Background(), s, client.MergeFrom(orig)); err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("ann-early-%d", i)
		ann := newAnnouncement(t, name, func(sp *v1.AnnouncementSpec) {
			sp.EventStartsAt, sp.EventEndsAt = mt(c.from), mt(c.from+time.Hour)
			sp.EndsAt = *mt(c.from + 2*time.Hour)
		})
		id := name + ".1"
		if c.want != "" {
			eventually(t, "soon", func() bool { return sentAnnotation(sess) == id+c.want })
		}
		settle()
		if got := sentAnnotation(sess); got != "" && got != id+c.want {
			t.Errorf("%s: annotation %q", name, got)
		}
		wantN := 0
		if c.want != "" {
			wantN = 1
		}
		if n := len(noticesFor(t, sess, id)); n != wantN {
			t.Errorf("%s: %d notices, want %d", name, n, wantN)
		}
		_ = k8s.Delete(context.Background(), ann)
	}
}

func TestAnnouncementIsDeletedSevenDaysAfterItEnds(t *testing.T) {
	requireEnv(t)
	for name, ide := range map[string]bool{"ann-old-ide": true, "ann-old-plain": false} {
		a := newAnnouncement(t, name, func(s *v1.AnnouncementSpec) {
			s.IDE = ide
			s.StartsAt, s.EndsAt = *mt(-10 * 24 * time.Hour), *mt(-7*24*time.Hour - time.Minute)
		})
		eventually(t, name+" deleted", func() bool { return notFound(a.DeepCopy()) })
	}
	// still there one day after it ends
	b := newAnnouncement(t, "ann-recent", func(s *v1.AnnouncementSpec) {
		s.IDE = false
		s.StartsAt, s.EndsAt = *mt(-3 * 24 * time.Hour), *mt(-24 * time.Hour)
	})
	settle()
	if notFound(b) {
		t.Error("an announcement that ended a day ago is deleted")
	}
}

func TestAnnouncementFailureIsNotRecordedAndRetried(t *testing.T) {
	requireEnv(t)
	readySession(t, "s-ann-fail")
	agent.set(func(a *fakeAgent) { a.notifyFail = true })
	defer agent.set(func(a *fakeAgent) { a.notifyFail = false })
	newAnnouncement(t, "ann-fail", nil)
	eventually(t, "attempts", func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()
		return agent.notifyTries >= 2
	})
	if v := sentAnnotation("s-ann-fail"); v != "" {
		t.Errorf("annotation %q after a failed send", v)
	}
	agent.set(func(a *fakeAgent) { a.notifyFail = false })
	eventually(t, "retry", func() bool { return len(noticesFor(t, "s-ann-fail", "ann-fail.1")) == 1 })
	eventually(t, "recorded", func() bool { return sentAnnotation("s-ann-fail") == "ann-fail.1:start" })
}

func TestAnnouncementReachesASessionThatBecomesReadyLater(t *testing.T) {
	requireEnv(t)
	newAnnouncement(t, "ann-late", nil)
	readySession(t, "s-ann-late")
	eventually(t, "notice", func() bool { return len(noticesFor(t, "s-ann-late", "ann-late.1")) == 1 })
}
