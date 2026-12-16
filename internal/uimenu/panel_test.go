package uimenu

import (
	"testing"
	"time"

	uiglass "github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPanelOpaqueOverUnderlyingContent(t *testing.T) {
	red := s.RGB(255, 0, 0)
	for _, tc := range []struct {
		name  string
		theme *ui.Theme
		wantR uint8
		maxR  uint8
	}{
		{"light", ui.LightTheme(), 255, 255},
		{"dark", ui.DarkTheme(), 0, 70},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt := ui.NewTester(func() {
				ui.Themed(tc.theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(red)).Children(func() {
					ui.Column().Style(s.Padding(20)).Children(func() {
						ui.Button("Open").PopoverMenuButton(func(m *ui.Menu) {
							m.Item("First")
							m.Item("Second")
						}, ui.PopoverMenuButtonOptions{
							Panel: Panel(ui.Current().Theme()),
						})
					})
				})
			}, 400, 300)

			tt.Frame()
			tt.Click("Open")
			tt.Advance(time.Second)

			r, ok := tt.Find("First")
			if !ok {
				t.Fatal("menu item First not found")
			}
			// Sample the 2px gap right below the first menu item: this hits the
			// menu panel's own surface directly over the red backdrop.
			px := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H+1))
			if tc.name == "light" {
				if px.R != 255 || px.G != 255 || px.B != 255 {
					t.Fatalf("light panel leaked backdrop: got rgba(%d,%d,%d,%d), want opaque white", px.R, px.G, px.B, px.A)
				}
			} else {
				if px.R > tc.maxR {
					t.Fatalf("dark panel leaked red backdrop: got rgba(%d,%d,%d,%d)", px.R, px.G, px.B, px.A)
				}
			}
		})
	}
}

func TestGlassMaterialOpaqueUnderReduceTransparency(t *testing.T) {
	red := s.RGB(255, 0, 0)
	white := s.RGB(255, 255, 255)
	darkOpaque := s.RGB(44, 47, 56)

	translucentLight := *ui.LightTheme()
	translucentLight.Surface = white.Alpha(0.54)
	translucentDark := *ui.DarkTheme()
	translucentDark.Surface = white.Alpha(0.09)

	for _, tc := range []struct {
		name   string
		theme  *ui.Theme
		tint   s.Color
		opaque s.Color
	}{
		{"light", ui.LightTheme(), white.Alpha(0.58), white},
		{"dark", ui.DarkTheme(), s.RGBA(44, 47, 56, 0.44), darkOpaque},
		{"space-light-translucent-surface", &translucentLight, white.Alpha(0.58), white},
		{"space-dark-translucent-surface", &translucentDark, s.RGBA(44, 47, 56, 0.44), darkOpaque},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mat := GlassMaterial{
				Glass:  uiglass.Glass{Style: uiglass.Regular, Tint: tc.tint, Clarity: 0.20},
				Opaque: tc.opaque,
			}
			tt := ui.NewTester(func() {
				ui.Themed(tc.theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(red)).Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Left(40), s.Top(30), s.Width(220), s.Height(120), s.Radius(14), s.Background(s.Transparent)).
						Material(mat)
				})
			}, 320, 200)
			tt.Frame()

			// Normal mode: Liquid Glass lets the blurred red backdrop show through.
			before := tt.Image().RGBAAt(150, 90)
			if before.R <= before.G+10 {
				t.Fatalf("expected translucent glass tinting red backdrop before ReduceTransparency, got rgba(%d,%d,%d,%d)", before.R, before.G, before.B, before.A)
			}

			// ReduceTransparency on (e.g. Windows EnableTransparency=0): must be 100% opaque.
			tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
			tt.Frame()
			got := tt.Image().RGBAAt(150, 90)
			if got.R != tc.opaque.R || got.G != tc.opaque.G || got.B != tc.opaque.B || got.A != 255 {
				t.Fatalf("ReduceTransparency glass leaked backdrop: got rgba(%d,%d,%d,%d), want rgba(%d,%d,%d,255)",
					got.R, got.G, got.B, got.A, tc.opaque.R, tc.opaque.G, tc.opaque.B)
			}

			// ReduceTransparency off again: Liquid Glass returns.
			tt.SetPreferences(ui.Preferences{})
			tt.Frame()
			after := tt.Image().RGBAAt(150, 90)
			if after.R <= after.G+10 {
				t.Fatalf("expected Liquid Glass to return after disabling ReduceTransparency, got rgba(%d,%d,%d,%d)", after.R, after.G, after.B, after.A)
			}
		})
	}
}
