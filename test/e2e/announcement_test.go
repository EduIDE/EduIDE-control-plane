//go:build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"
)

type annAuthor struct {
	Name string `json:"name"`
}

type adminAnn struct {
	Name      string     `json:"name"`
	Revision  int        `json:"revision"`
	Message   string     `json:"message"`
	Ide       bool       `json:"ide"`
	SentTo    int        `json:"sentTo"`
	CreatedBy *annAuthor `json:"createdBy"`
}

// publicAnnouncements reads /status without a token and returns the raw announcement objects.
func publicAnnouncements(t testing.TB) []map[string]any {
	t.Helper()
	resp, err := testHTTPClient(t, false, true).Get(apiBase + "/status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var st struct {
		Announcements []map[string]any `json:"announcements"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&st) != nil {
		t.Fatalf("status: HTTP %d", resp.StatusCode)
	}
	return st.Announcements
}

func hasPublicID(t testing.TB, id string) bool {
	return slices.ContainsFunc(publicAnnouncements(t), func(m map[string]any) bool { return m["id"] == id })
}

func noticeCount(ds dataState) int {
	n := 0
	for _, k := range ds.Notices {
		if k == "info" {
			n++
		}
	}
	return n
}

// The admin API is for alice (realm role eduide-admin), the notice reaches a running session, the public status is cached for 15 s.
func TestAnnouncementLifecycle(t *testing.T) {
	a := newAPI(t, alice)
	b := newAPI(t, bob)

	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if status, _ := b.do(m, "/admin/announcements", map[string]any{}); status != 403 {
			t.Fatalf("bob %s: status %d, want 403", m, status)
		}
	}
	if status, _ := a.do(http.MethodGet, "/admin/announcements", nil); status != 200 {
		t.Fatalf("alice GET: status %d", status)
	}

	now := time.Now().UTC()
	body := map[string]any{
		"message":  "e2e: maintenance tonight",
		"link":     "https://example.org/maintenance",
		"startsAt": now.Add(-time.Minute).Format(time.RFC3339),
		"endsAt":   now.Add(30 * time.Minute).Format(time.RFC3339),
		"ide":      true,
	}
	status, raw := a.do(http.MethodPost, "/admin/announcements", body)
	var created adminAnn
	if status != 201 || json.Unmarshal(raw, &created) != nil || created.Name == "" {
		t.Fatalf("create: status %d", status)
	}
	name := created.Name
	t.Cleanup(func() { a.do(http.MethodDelete, "/admin/announcements/"+name, nil) })
	if created.Revision != 1 || created.CreatedBy == nil || created.CreatedBy.Name != "alice" {
		t.Fatalf("created: %+v", created)
	}

	// Only the allowlisted fields are public.
	id1 := name + ".1"
	eventually(t, 45*time.Second, "announcement in /status", func() bool { return hasPublicID(t, id1) })
	for _, m := range publicAnnouncements(t) {
		if m["id"] != id1 {
			continue
		}
		for k := range m {
			if !slices.Contains([]string{"id", "message", "link", "startsAt", "endsAt", "eventStartsAt", "eventEndsAt"}, k) {
				t.Errorf("public announcement has field %q", k)
			}
		}
		if m["message"] != body["message"] || m["link"] != body["link"] {
			t.Errorf("public announcement: %v", m)
		}
	}

	// A running session gets the notice.
	s := a.mustLaunch(LaunchRequest{Template: "plain"})
	s = a.waitPhase(s.Name, 3*time.Minute, "Ready", "Failed")
	if s.Phase != "Ready" {
		t.Fatalf("phase %s: %s", s.Phase, s.Message)
	}
	owner := browserLogin(t, alice, "https://"+instanceHost+"/oauth2/login")
	notices := func() int {
		ds, st, err := fetchDataState(owner, s.URL)
		if err != nil || st != 200 {
			return -1
		}
		return noticeCount(ds)
	}
	// before is a successful count, so a failed read later cannot pass for "no new notice yet".
	before := -1
	eventually(t, 2*time.Minute, "info notice in the session", func() bool { before = notices(); return before >= 1 })
	adminGet := func() adminAnn {
		_, raw := a.do(http.MethodGet, "/admin/announcements", nil)
		var list []adminAnn
		_ = json.Unmarshal(raw, &list)
		for _, x := range list {
			if x.Name == name {
				return x
			}
		}
		return adminAnn{}
	}
	eventually(t, time.Minute, "sentTo >= 1", func() bool { return adminGet().SentTo >= 1 })

	// Show as new: revision 2, a second notice.
	body["showAsNew"] = true
	status, raw = a.do(http.MethodPut, "/admin/announcements/"+name, body)
	var updated adminAnn
	if status != 200 || json.Unmarshal(raw, &updated) != nil || updated.Revision != 2 {
		t.Fatalf("update: status %d, %+v", status, updated)
	}
	id2 := name + ".2"
	eventually(t, 45*time.Second, "revision 2 in /status", func() bool { return hasPublicID(t, id2) })
	eventually(t, 2*time.Minute, "second info notice", func() bool { return notices() > before })

	if status, _ := a.do(http.MethodDelete, "/admin/announcements/"+name, nil); status != 204 {
		t.Fatalf("delete: status %d", status)
	}
	eventually(t, 45*time.Second, "announcement gone from /status", func() bool { return !hasPublicID(t, id2) })
}

func TestAnnouncementValidation(t *testing.T) {
	a := newAPI(t, alice)
	now := time.Now().UTC()
	valid := func() map[string]any {
		return map[string]any{
			"message":  "e2e invalid input",
			"startsAt": now.Add(-time.Minute).Format(time.RFC3339),
			"endsAt":   now.Add(time.Hour).Format(time.RFC3339),
		}
	}
	bad := valid()
	bad["endsAt"] = now.Add(-time.Hour).Format(time.RFC3339)
	badLink := valid()
	badLink["link"] = "https://#x"
	for name, body := range map[string]map[string]any{"end before start": bad, "link without host": badLink} {
		status, raw := a.do(http.MethodPost, "/admin/announcements", body)
		if status != 400 {
			var created adminAnn
			if json.Unmarshal(raw, &created) == nil && created.Name != "" {
				a.do(http.MethodDelete, "/admin/announcements/"+created.Name, nil)
			}
			t.Errorf("%s: status %d, want 400", name, status)
		}
	}
}
