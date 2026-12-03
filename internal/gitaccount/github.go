package gitaccount

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/EduIDE/EduIDE-control-plane/internal/gitapi"
)

// github is a GitHub OAuth App (also on GitHub Enterprise Server). Its tokens do not expire, unless the app has
// "expire user authorization tokens" switched on: then they live eight hours and come with a refresh token.
type github struct{ *oauth }

func (g *github) AuthorizeURL(redirectURI, state, challenge string) string {
	return g.authorize("/login/oauth/authorize", "repo", redirectURI, state, challenge, nil)
}

func (g *github) Exchange(ctx context.Context, code, verifier, redirectURI string) (Token, error) {
	return g.exchange(ctx, "/login/oauth/access_token", code, verifier, redirectURI)
}

func (g *github) Refresh(ctx context.Context, refreshToken string) (Token, error) {
	return g.form(ctx, "refresh", g.ep.Web+"/login/oauth/access_token", url.Values{"client_id": {g.cfg.ClientID}, "client_secret": {g.secret},
		"refresh_token": {refreshToken}, "grant_type": {"refresh_token"}})
}

func (g *github) Account(ctx context.Context, accessToken string) (Account, error) {
	var u struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := g.getJSON(ctx, "account", g.ep.API+"/user", accessToken, &u); err != nil {
		return Account{}, err
	}
	if u.ID == 0 || u.Login == "" {
		return Account{}, fmt.Errorf("account: incomplete answer")
	}
	acc := Account{ID: u.ID, Login: u.Login, DisplayName: orElse(u.Name, u.Login)}
	// Only github.com has a known no-reply format. GitHub Enterprise Server hosts differ per installation, so the
	// launch falls back to the identity provider values there instead of a guessed address.
	if strings.EqualFold(g.cfg.Host, "github.com") {
		acc.NoReplyEmail = fmt.Sprintf("%d+%s@users.noreply.github.com", u.ID, u.Login)
	}
	return acc, nil
}

// Revoke deletes this one token. The grant endpoint would end every token of the user for the app, including
// those of other devices.
func (g *github) Revoke(ctx context.Context, t Token) error {
	body, _ := json.Marshal(map[string]string{"access_token": t.Access})
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, g.ep.API+"/applications/"+g.cfg.ClientID+"/token", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.SetBasicAuth(g.cfg.ClientID, g.secret)
	req.Header.Set("Content-Type", "application/json")
	status, _, err := g.do(req)
	if err != nil {
		return fmt.Errorf("revoke: %w", errUnwrap(err))
	}
	// 404 and 422 both mean the token is already gone.
	if status != http.StatusNoContent && status != http.StatusNotFound && status != http.StatusUnprocessableEntity {
		return providerError("revoke", status, "")
	}
	return nil
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Repositories reads /user/repos, which has no name search.
// shortcut: reads at most 3 pages of 100 and filters here, so a match deeper than 300 repositories is not found; use the search API when that matters.
func (g *github) Repositories(ctx context.Context, accessToken, query string) ([]Repository, error) {
	out := []Repository{}
	for page := 1; page <= 3 && len(out) < MaxRepositories; page++ {
		var l []struct {
			FullName  string    `json:"full_name"`
			Private   bool      `json:"private"`
			PushedAt  time.Time `json:"pushed_at"`
			UpdatedAt time.Time `json:"updated_at"`
		}
		u := fmt.Sprintf("%s/user/repos?sort=pushed&per_page=100&page=%d", g.ep.API, page)
		if err := g.getJSON(ctx, "repositories", u, accessToken, &l); err != nil {
			return nil, err
		}
		for _, r := range l {
			if len(out) < MaxRepositories && matches(r.FullName, query) {
				if r.PushedAt.IsZero() {
					r.PushedAt = r.UpdatedAt
				}
				out = append(out, Repository{FullName: r.FullName, URL: "https://" + g.cfg.Host + "/" + r.FullName, Private: r.Private, UpdatedAt: r.PushedAt})
			}
		}
		if len(l) < 100 {
			break
		}
	}
	return usable(out), nil
}

func matches(name, query string) bool {
	return strings.Contains(strings.ToLower(name), strings.ToLower(query))
}

// usable drops names the start link would refuse anyway.
func usable(l []Repository) []Repository {
	return slices.DeleteFunc(l, func(r Repository) bool { _, ok := gitapi.CanonicalRepo(r.FullName); return !ok })
}
