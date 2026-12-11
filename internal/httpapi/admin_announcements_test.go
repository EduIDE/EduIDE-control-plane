package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/EduIDE/EduIDE-control-plane/api/v1alpha1"
	"github.com/EduIDE/EduIDE-control-plane/internal/config"
)

// announcement builds an object; offsets are relative to adminNow.
func announcement(name, msg string, start, end, evStart, evEnd time.Duration) *v1alpha1.Announcement {
	t := func(d time.Duration) metav1.Time { return metav1.NewTime(adminNow.Add(d)) }
	a := &v1alpha1.Announcement{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS},
		Spec: v1alpha1.AnnouncementSpec{Message: msg, StartsAt: t(start), EndsAt: t(end), Revision: 1}}
	if evStart != 0 {
		es, ee := t(evStart), t(evEnd)
		a.Spec.EventStartsAt, a.Spec.EventEndsAt = &es, &ee
	}
	return a
}

func annBody(mut func(m map[string]any)) map[string]any {
	m := map[string]any{
		"message":  "Maintenance",
		"startsAt": adminNow.Format(time.RFC3339),
		"endsAt":   adminNow.Add(48 * time.Hour).Format(time.RFC3339),
	}
	if mut != nil {
		mut(m)
	}
	return m
}

func getAnn(t *testing.T, e *env, name string) v1alpha1.Announcement {
	t.Helper()
	var a v1alpha1.Announcement
	if err := e.k.Get(context.Background(), client.ObjectKey{Namespace: testNS, Name: name}, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAnnouncementsAuth(t *testing.T) {
	body := annBody(nil)
	reqs := []struct {
		method, path string
		body         any
	}{{"GET", "/admin/announcements", nil}, {"POST", "/admin/announcements", body}, {"PUT", "/admin/announcements/ann-a", body}, {"DELETE", "/admin/announcements/ann-a", nil}}
	t.Run("403 without the role", func(t *testing.T) {
		e := newAdminEnv(t, nil, announcement("ann-a", "x", 0, time.Hour, 0, 0))
		for _, r := range reqs {
			for _, tok := range []string{"teacher", "alice"} {
				if rec := e.do(r.method, r.path, tok, r.body); rec.Code != 403 {
					t.Errorf("%s %s as %s: %d", r.method, r.path, tok, rec.Code)
				}
			}
		}
		if n := len(getAnnList(t, e)); n != 1 {
			t.Fatalf("a forbidden request changed data: %d", n)
		}
	})
	t.Run("404 without oidc.admin", func(t *testing.T) {
		e := newAdminEnv(t, func(c *config.Config) { c.OIDC.Admin = nil })
		for _, r := range reqs {
			for _, tok := range []string{"", "root"} {
				if rec := e.do(r.method, r.path, tok, r.body); rec.Code != 404 {
					t.Errorf("%s %s as %q: %d", r.method, r.path, tok, rec.Code)
				}
			}
		}
	})
}

func getAnnList(t *testing.T, e *env) []AdminAnnouncement {
	t.Helper()
	rec := e.do("GET", "/admin/announcements", "root", nil)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return decode[[]AdminAnnouncement](t, rec)
}

func TestAnnouncementValidationErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		mut  func(m map[string]any)
		want string
	}{
		{"empty message", func(m map[string]any) { m["message"] = "" }, "message"},
		{"message too long", func(m map[string]any) { m["message"] = strings.Repeat("a", 1025) }, "message"},
		{"control character", func(m map[string]any) { m["message"] = "a\x1bb" }, "control characters"},
		{"blank message", func(m map[string]any) { m["message"] = " \n  " }, "blank"},
		{"bidi override", func(m map[string]any) { m["message"] = "a\u202eb" }, "bidirectional"},
		{"bidi isolate", func(m map[string]any) { m["message"] = "a\u2069b" }, "bidirectional"},
		{"left-to-right mark", func(m map[string]any) { m["message"] = "a\u200eb" }, "bidirectional"},
		{"arabic letter mark", func(m map[string]any) { m["message"] = "a\u061cb" }, "bidirectional"},
		{"markdown link", func(m map[string]any) { m["message"] = "[https://a.example](https://b.example)" }, "Markdown"},
		{"link uppercase scheme", func(m map[string]any) { m["link"] = "HTTPS://example.org/" }, "link"},
		{"link whitespace", func(m map[string]any) { m["link"] = "https://example.org/a b" }, "link"},
		{"link unicode space", func(m map[string]any) { m["link"] = "https://example.org/a\u00a0b" }, "link"},
		{"tab", func(m map[string]any) { m["message"] = "a\tb" }, "control characters"},
		{"link scheme", func(m map[string]any) { m["link"] = "ftp://example.org/" }, "link"},
		{"link javascript", func(m map[string]any) { m["link"] = "javascript:alert(1)" }, "link"},
		{"link credentials", func(m map[string]any) { m["link"] = "https://user:pw@example.org/" }, "link"},
		{"link fragment only", func(m map[string]any) { m["link"] = "https://#x" }, "link"},
		{"link query only", func(m map[string]any) { m["link"] = "https://?q=1" }, "link"},
		{"link user", func(m map[string]any) { m["link"] = "https://user@example.org" }, "link"},
		{"link without host", func(m map[string]any) { m["link"] = "https:///x" }, "link"},
		{"link too long", func(m map[string]any) { m["link"] = "https://example.org/" + strings.Repeat("a", 2040) }, "link"},
		{"endsAt not after startsAt", func(m map[string]any) { m["endsAt"] = m["startsAt"] }, "endsAt must be after startsAt"},
		{"over 30 days", func(m map[string]any) { m["endsAt"] = adminNow.Add(721 * time.Hour).Format(time.RFC3339) }, "30 days"},
		{"only eventStartsAt", func(m map[string]any) { m["eventStartsAt"] = adminNow.Add(time.Hour).Format(time.RFC3339) }, "go together"},
		{"only eventEndsAt", func(m map[string]any) { m["eventEndsAt"] = adminNow.Add(time.Hour).Format(time.RFC3339) }, "go together"},
		{"eventEndsAt not after eventStartsAt", func(m map[string]any) {
			m["eventStartsAt"], m["eventEndsAt"] = adminNow.Add(time.Hour).Format(time.RFC3339), adminNow.Add(time.Hour).Format(time.RFC3339)
		}, "eventEndsAt must be after eventStartsAt"},
		{"event starts after endsAt", func(m map[string]any) {
			m["eventStartsAt"], m["eventEndsAt"] = adminNow.Add(49*time.Hour).Format(time.RFC3339), adminNow.Add(50*time.Hour).Format(time.RFC3339)
		}, "eventStartsAt must not be after endsAt"},
		{"unknown field", func(m map[string]any) { m["severity"] = "high" }, "not valid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAdminEnv(t, nil, announcement("ann-a", "x", 0, time.Hour, 0, 0))
			for _, r := range []struct{ method, path string }{{"POST", "/admin/announcements"}, {"PUT", "/admin/announcements/ann-a"}} {
				rec := e.do(r.method, r.path, "root", annBody(tc.mut))
				if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"invalid-input"`) || !strings.Contains(rec.Body.String(), tc.want) {
					t.Errorf("%s: %d %s", r.method, rec.Code, rec.Body)
				}
			}
			if a := getAnn(t, e, "ann-a"); a.Spec.Message != "x" {
				t.Error("a rejected update changed the object")
			}
		})
	}
}

func TestAnnouncementCreate(t *testing.T) {
	e := newAdminEnv(t, nil)
	rec := e.do("POST", "/admin/announcements", "root", annBody(func(m map[string]any) {
		m["message"], m["link"], m["ide"] = "Line 1\nLine 2", "https://status.example.org/maint", true
		m["eventStartsAt"], m["eventEndsAt"] = adminNow.Add(24*time.Hour).Format(time.RFC3339), adminNow.Add(26*time.Hour).Format(time.RFC3339)
	}))
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[AdminAnnouncement](t, rec)
	if !strings.HasPrefix(got.Name, "ann-") || got.Revision != 1 || !got.Ide || got.Message != "Line 1\nLine 2" || *got.Link != "https://status.example.org/maint" || got.EventStartsAt == nil {
		t.Fatalf("%+v", got)
	}
	for _, by := range []*AnnouncementAuthor{got.CreatedBy, got.UpdatedBy} {
		if by == nil || by.Name != "root" || !by.At.Equal(adminNow) {
			t.Fatalf("author: %+v", by)
		}
	}
	stored := getAnn(t, e, got.Name)
	if stored.Spec.Revision != 1 || stored.Status.CreatedBy == nil || stored.Status.CreatedBy.Name != "root" || stored.Status.UpdatedBy == nil {
		t.Fatalf("%+v", stored)
	}
	if l := getAnnList(t, e); len(l) != 1 || l[0].Name != got.Name {
		t.Fatalf("%+v", l)
	}
}

func TestAnnouncementLimit(t *testing.T) {
	var objs []client.Object
	for i := 0; i < maxAnnouncements-1; i++ {
		objs = append(objs, announcement(fmt.Sprintf("ann-%02d", i), "x", 0, time.Hour, 0, 0))
	}
	e := newAdminEnv(t, nil, objs...)
	if rec := e.do("POST", "/admin/announcements", "root", annBody(nil)); rec.Code != 201 {
		t.Fatalf("the 20th: %d %s", rec.Code, rec.Body)
	}
	rec := e.do("POST", "/admin/announcements", "root", annBody(nil))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"announcement-limit-reached"`) {
		t.Fatalf("the 21st: %d %s", rec.Code, rec.Body)
	}
	if n := len(getAnnList(t, e)); n != maxAnnouncements {
		t.Fatalf("%d", n)
	}
	if rec := e.do("DELETE", "/admin/announcements/ann-00", "root", nil); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	if rec := e.do("POST", "/admin/announcements", "root", annBody(nil)); rec.Code != 201 {
		t.Fatalf("after a delete: %d", rec.Code)
	}
}

func TestAnnouncementUpdate(t *testing.T) {
	for _, tc := range []struct {
		name      string
		showAsNew any
		wantRev   int
	}{{"plain update keeps the revision", nil, 3}, {"false keeps the revision", false, 3}, {"showAsNew raises it", true, 4}} {
		t.Run(tc.name, func(t *testing.T) {
			a := announcement("ann-a", "old", 0, 48*time.Hour, 24*time.Hour, 26*time.Hour)
			a.Spec.Revision, a.Spec.Link, a.Spec.IDE = 3, "https://old.example.org/", true
			e := newAdminEnv(t, nil, a)
			orig := getAnn(t, e, "ann-a")
			orig.Status.CreatedBy = &v1alpha1.AnnouncementAuthor{Name: "first", At: metav1.NewTime(adminNow.Add(-time.Hour))}
			orig.Status.UpdatedBy = orig.Status.CreatedBy
			if err := e.k.Status().Update(context.Background(), &orig); err != nil {
				t.Fatal(err)
			}
			rec := e.do("PUT", "/admin/announcements/ann-a", "root", annBody(func(m map[string]any) {
				m["message"] = "new"
				if tc.showAsNew != nil {
					m["showAsNew"] = tc.showAsNew
				}
			}))
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			got := decode[AdminAnnouncement](t, rec)
			if got.Revision != tc.wantRev || got.Message != "new" || got.Ide || got.Link != nil || got.EventStartsAt != nil {
				t.Fatalf("PUT replaces the spec: %+v", got)
			}
			if got.CreatedBy == nil || got.CreatedBy.Name != "first" || got.UpdatedBy == nil || got.UpdatedBy.Name != "root" || !got.UpdatedBy.At.Equal(adminNow) {
				t.Fatalf("authors: %+v %+v", got.CreatedBy, got.UpdatedBy)
			}
			if s := getAnn(t, e, "ann-a"); int(s.Spec.Revision) != tc.wantRev || s.Spec.Message != "new" || s.Status.UpdatedBy.Name != "root" {
				t.Fatalf("stored: %+v", s)
			}
		})
	}
}

func TestAnnouncementNotFound(t *testing.T) {
	e := newAdminEnv(t, nil)
	for _, r := range []struct {
		method string
		body   any
	}{{"PUT", annBody(nil)}, {"DELETE", nil}} {
		rec := e.do(r.method, "/admin/announcements/ann-nope", "root", r.body)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"not-found"`) {
			t.Errorf("%s: %d %s", r.method, rec.Code, rec.Body)
		}
	}
}

func TestAnnouncementDelete(t *testing.T) {
	e := newAdminEnv(t, nil, announcement("ann-a", "x", 0, time.Hour, 0, 0), announcement("ann-b", "y", 0, time.Hour, 0, 0))
	if rec := e.do("DELETE", "/admin/announcements/ann-a", "root", nil); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if l := getAnnList(t, e); len(l) != 1 || l[0].Name != "ann-b" {
		t.Fatalf("%+v", l)
	}
}

func TestAnnouncementListOrder(t *testing.T) {
	e := newAdminEnv(t, nil,
		announcement("ann-c", "c", time.Hour, 5*time.Hour, 0, 0),
		announcement("ann-b", "b", -time.Hour, 5*time.Hour, 0, 0),
		announcement("ann-a", "a", time.Hour, 5*time.Hour, 0, 0))
	var names []string
	for _, a := range getAnnList(t, e) {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "ann-b,ann-a,ann-c" {
		t.Fatal(names)
	}
}

// logBuf captures the default slog logger for one test.
func logBuf(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &b
}

func TestAnnouncementAuditLog(t *testing.T) {
	buf := logBuf(t)
	e := newAdminEnv(t, nil)
	created := decode[AdminAnnouncement](t, e.do("POST", "/admin/announcements", "root", annBody(nil)))
	e.do("PUT", "/admin/announcements/"+created.Name, "root", annBody(func(m map[string]any) {
		m["message"] = "secret new text"
		m["ide"] = true
		m["link"] = "https://example.org/x"
		m["endsAt"] = adminNow.Add(72 * time.Hour).Format(time.RFC3339)
		m["showAsNew"] = true
	}))
	e.do("DELETE", "/admin/announcements/"+created.Name, "root", nil)
	out := buf.String()
	for _, want := range []string{"action=create", "action=update", "action=delete", "name=" + created.Name, "admin=root", "revision=2",
		"message: changed", "ide: false -> true", "endsAt: 2026-11-21T12:00:00Z -> 2026-11-22T12:00:00Z", `link: \"\" -> \"https://example.org/x\"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret new text") || strings.Contains(out, "Maintenance") {
		t.Errorf("the log must not contain the message text:\n%s", out)
	}
}

func TestPublicAnnouncements(t *testing.T) {
	h := time.Hour
	e := newAdminEnv(t, nil,
		announcement("ann-past", "past", -48*h, -h, 0, 0),
		announcement("ann-future", "future", h, 5*h, 0, 0),
		announcement("ann-ended-now", "ends exactly now", -5*h, 0, 0, 0),
		announcement("ann-b-notice", "notice", -3*h, 5*h, 0, 0),
		announcement("ann-a-notice", "same start", -3*h, 5*h, 0, 0),
		announcement("ann-event", "maintenance", -10*h, 20*h, 4*h, 6*h),
		announcement("ann-event-early", "earlier event", -2*h, 20*h, 2*h, 3*h),
	)
	rev := getAnn(t, e, "ann-event")
	rev.Spec.Revision, rev.Spec.Link = 5, "https://status.example.org/"
	if err := e.k.Update(context.Background(), &rev); err != nil {
		t.Fatal(err)
	}
	st, _ := publicGet(t, e)
	if st.Announcements == nil {
		t.Fatal("no announcements")
	}
	var ids []string
	for _, a := range *st.Announcements {
		ids = append(ids, a.Id)
	}
	// notices sort by startsAt (-3h, name), events by eventStartsAt (+2h, +4h)
	if want := "ann-a-notice.1,ann-b-notice.1,ann-event-early.1,ann-event.5"; strings.Join(ids, ",") != want {
		t.Fatalf("got %v, want %s", ids, want)
	}
	last := (*st.Announcements)[3]
	if last.Message != "maintenance" || *last.Link != "https://status.example.org/" || last.EventStartsAt == nil || last.EventEndsAt == nil {
		t.Fatalf("%+v", last)
	}
}

func TestPublicAnnouncementsAbsentWhenNone(t *testing.T) {
	e := newAdminEnv(t, nil, announcement("ann-past", "past", -48*time.Hour, -time.Hour, 0, 0))
	_, rec := publicGet(t, e)
	if strings.Contains(rec.Body.String(), "announcements") {
		t.Fatalf("must be absent, not empty: %s", rec.Body)
	}
}

// Parallel creates pass the count check together; the ResourceQuota of the chart refuses the surplus.
func TestAnnouncementCreateRefusedByTheQuota(t *testing.T) {
	e := newAdminEnv(t, nil)
	e.srv.w = interceptor.NewClient(e.k.(client.WithWatch), interceptor.Funcs{
		Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
			return apierrors.NewForbidden(schema.GroupResource{Resource: "announcements"}, "", errors.New("exceeded quota: eduide-announcements"))
		},
	})
	rec := e.do("POST", "/admin/announcements", "root", annBody(nil))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"announcement-limit-reached"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// A conflict on the status write (the operator patches sentTo) must not run the spec update twice.
func TestAnnouncementUpdateIsNotDoubledByAStatusConflict(t *testing.T) {
	buf := logBuf(t)
	e := newAdminEnv(t, nil, announcement("ann-a", "old", 0, 48*time.Hour, 0, 0))
	updates, patches := 0, 0
	e.srv.w = interceptor.NewClient(e.k.(client.WithWatch), interceptor.Funcs{
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			updates++
			return c.Update(ctx, obj, opts...)
		},
		SubResourcePatch: func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
			patches++
			return apierrors.NewConflict(schema.GroupResource{}, "ann-a", errors.New("operator wrote"))
		},
	})
	rec := e.do("PUT", "/admin/announcements/ann-a", "root", annBody(func(m map[string]any) { m["message"] = "new"; m["showAsNew"] = true }))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if updates != 1 || patches != 1 {
		t.Errorf("%d spec updates, %d status patches, want 1 each", updates, patches)
	}
	got := getAnn(t, e, "ann-a")
	if got.Spec.Message != "new" || got.Spec.Revision != 2 || got.Status.UpdatedBy != nil {
		t.Errorf("stored: message %q, revision %d, updatedBy %+v", got.Spec.Message, got.Spec.Revision, got.Status.UpdatedBy)
	}
	if out := buf.String(); !strings.Contains(out, "cannot write the author") || !strings.Contains(out, "message: changed") || !strings.Contains(out, "revision=2") {
		t.Errorf("audit diff:\n%s", out)
	}
}

// A spec conflict retries with the revision of the first read plus one, not plus two.
func TestAnnouncementUpdateRetryKeepsOneBump(t *testing.T) {
	e := newAdminEnv(t, nil, announcement("ann-a", "old", 0, 48*time.Hour, 0, 0))
	fails := 1
	e.srv.w = interceptor.NewClient(e.k.(client.WithWatch), interceptor.Funcs{
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if fails > 0 {
				fails--
				return apierrors.NewConflict(schema.GroupResource{}, "ann-a", errors.New("stale"))
			}
			return c.Update(ctx, obj, opts...)
		},
	})
	rec := e.do("PUT", "/admin/announcements/ann-a", "root", annBody(func(m map[string]any) { m["showAsNew"] = true }))
	if rec.Code != 200 || getAnn(t, e, "ann-a").Spec.Revision != 2 {
		t.Fatalf("%d %s, revision %d", rec.Code, rec.Body, getAnn(t, e, "ann-a").Spec.Revision)
	}
}

// A concurrent showAsNew between our read and our write is retried on top of the fresh revision, never rolled back.
func TestAnnouncementUpdateRevisionComesFromTheFreshRead(t *testing.T) {
	e := newAdminEnv(t, nil, announcement("ann-a", "old", 0, 48*time.Hour, 0, 0))
	raced := false
	e.srv.w = interceptor.NewClient(e.k.(client.WithWatch), interceptor.Funcs{
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if !raced {
				raced = true
				var cur v1alpha1.Announcement
				if err := c.Get(ctx, client.ObjectKeyFromObject(obj), &cur); err != nil {
					return err
				}
				cur.Spec.Revision++
				if err := c.Update(ctx, &cur); err != nil {
					return err
				}
				return apierrors.NewConflict(schema.GroupResource{}, "ann-a", errors.New("stale"))
			}
			return c.Update(ctx, obj, opts...)
		},
	})
	rec := e.do("PUT", "/admin/announcements/ann-a", "root", annBody(func(m map[string]any) { m["showAsNew"] = true }))
	if rec.Code != 200 || !raced {
		t.Fatalf("%d %s, raced %v", rec.Code, rec.Body, raced)
	}
	if rev := getAnn(t, e, "ann-a").Spec.Revision; rev != 3 {
		t.Errorf("revision %d, want 3 (concurrent bump 2, plus ours)", rev)
	}
}

func TestAnnouncementLinkRule(t *testing.T) {
	e := newAdminEnv(t, nil)
	for link, want := range map[string]int{
		"https://example.org?email=a@b":                    201,
		"https://example.org/%ZZ":                          201,
		"https://example.org/" + strings.Repeat("é", 1100): 201,
		"https://example.org/" + strings.Repeat("é", 2030): 400,
	} {
		if rec := e.do("POST", "/admin/announcements", "root", annBody(func(m map[string]any) { m["link"] = link })); rec.Code != want {
			t.Errorf("%.40s: %d, want %d", link, rec.Code, want)
		}
	}
}

func TestAnnouncementCreateSurvivesAFailedStatusWrite(t *testing.T) {
	e := newAdminEnv(t, nil)
	e.srv.w = interceptor.NewClient(e.k.(client.WithWatch), interceptor.Funcs{
		SubResourcePatch: func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
			return errors.New("boom")
		},
	})
	rec := e.do("POST", "/admin/announcements", "root", annBody(nil))
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := len(getAnnList(t, e)); n != 1 {
		t.Errorf("%d announcements", n)
	}
}
