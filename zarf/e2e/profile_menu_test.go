package e2e

import (
	"runtime/debug"
	"testing"
	"time"

	"github.com/andresbott/etna/zarf/e2e/etna"
	"github.com/andresbott/etna/zarf/e2e/instance"
)

// TestProfileMenu opens Settings and Documentation through the profile menu in the top bar,
// at desktop and at phone width.
func TestProfileMenu(t *testing.T) {
	cfg := instance.DefaultEnvCfg()
	inst, nav := SetupE2E(t, &cfg)

	for _, tc := range []struct {
		name          string
		width, height int
	}{
		{"desktop", 1400, 1000},
		{"phone", 390, 844},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic: %v\n%s", r, debug.Stack())
				}
			}()

			// A browser window has a minimum width, so set the width of the page itself.
			nav.Page.MustSetViewport(tc.width, tc.height, 1, false)
			page, err := nav.Navigate(etna.GetURL(inst.BaseURL, "/"))
			if err != nil {
				t.Fatalf("navigate: %v", err)
			}
			page = page.Timeout(20 * time.Second)

			// The button is at the right end of the top bar, without a scroll to the side.
			box := page.MustElement(".profile-button").MustWaitVisible().MustShape().Box()
			if right := box.X + box.Width; right > float64(tc.width) || right < float64(tc.width)-60 {
				t.Errorf("the profile button ends at %.0f px, want the right end of %d px", right, tc.width)
			}

			for _, link := range []struct{ label, path, content string }{
				{"Settings", "/settings/configuration", "General Settings"},
				{"Documentation", "/docs/overview", "What is Etna Finance"},
			} {
				page.MustElement(".profile-button").MustClick()
				menu := page.MustElement("#profile-menu").MustWaitStable()
				if user := menu.MustElement(".profile-name").MustText(); user != "admin" {
					t.Errorf("the menu shows the user %q, want %q", user, "admin")
				}

				menu.MustElementR("a", link.label).MustClick()
				page.MustWait(`path => location.pathname === path`, link.path)
				page.MustElementR("h3, span", link.content).MustWaitVisible()
				// the closed menu leaves the page, so the next click opens it again
				page.MustWait(`() => document.querySelector('#profile-menu') === null`)
			}
		})
	}
}
