package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Official Capataz palette:
// #37414B slate blue-grey (general background)
// #20212B deep charcoal-indigo (elevated chrome, toolbar, cards)
// #534145 warm plum-umber (hover/pressed)
// #73766A sage-olive (borders, muted chrome)
// #9E6752 terracotta copper (secondary accent, badges)
// #FED7A5 warm champagne peach (primary accent, active highlights)
// #DEDCDC warm light stone
// #B4182D deep crimson (notification badge background)
// #8EB69B sage green (app icon and rail service icon tile background)
const windowBgCSS = "#37414b"

var (
	frameBorderColor = s.RGBA(115, 118, 106, 0.45)
	tileBg           = s.Hex("#2e333b")
	tileBorder       = s.RGBA(255, 255, 255, 0.12)
	tileHoverBorder  = s.Hex("#fed7a5")
	tileTextColor    = s.Hex("#dedcdc")
	badgeRingColor   = s.Hex("#37414b")
	gearHoverBg      = s.RGBA(254, 215, 165, 0.14)

	railGrad = ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#2a3038"), At: 0},
			{Color: s.Hex("#262b33"), At: 0.6},
			{Color: s.Hex("#20242b"), At: 1},
		},
	}

	activeBarGrad = ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#fed7a5"), At: 0},
			{Color: s.Hex("#9e6752"), At: 0.6},
			{Color: s.Hex("#534145"), At: 1},
		},
	}

	activeTileBorderGrad = ui.LinearGradient{
		Angle: 135,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#f4cf6a"), At: 0},
			{Color: s.Hex("#d9ab43"), At: 0.6},
			{Color: s.Hex("#b9882f"), At: 1},
		},
	}

	tileShadow       = s.BoxShadow{Y: 2, Blur: 8, Color: s.RGBA(0, 0, 0, 0.35)}
	activeTileShadow = s.BoxShadow{Y: 0, Blur: 14, Color: s.RGBA(230, 182, 74, 0.45)}
	frameShadow      = s.BoxShadow{Y: 2, Blur: 14, Color: s.RGBA(0, 0, 0, 0.32)}

	fillStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Stretch),
		ui.GradientFill(railGrad),
	)
	sidebarSt = s.Of(
		s.Width(68),
		s.Shrink(0),
		s.Padding(12, 0),
		s.Gap(10),
		s.Align(s.Center),
	)
	railSlotSt = s.Of(
		s.Width(s.Fill),
		s.Position(s.Relative),
		s.Align(s.Center),
		s.Justify(s.Center),
	)
	activeBarSt = s.Of(
		s.Position(s.Absolute),
		s.Left(0),
		s.Top(8),
		s.Width(5),
		s.Height(32),
		s.Radius(0, 3, 3, 0),
		ui.GradientFill(activeBarGrad),
	)
	iconWrapSt = s.Of(
		s.Position(s.Relative),
		s.Width(48),
		s.Height(48),
	)
	iconButtonSt = s.Of(
		s.Width(48),
		s.Height(48),
		s.Radius(14),
		s.Overflow(s.Clip),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(tileBg),
		s.TextColor(tileTextColor),
		s.BorderWidth(1.5),
		s.BorderColor(tileBorder),
		s.Shadow(tileShadow),
		s.Hover(s.BorderColor(tileHoverBorder)),
	)
	iconButtonActiveSt = s.Of(
		iconButtonSt,
		s.BorderWidth(2),
		ui.BorderGradient(activeTileBorderGrad),
		s.Shadow(activeTileShadow),
	)
	gearButtonSt = s.Of(
		s.Width(40),
		s.Height(40),
		s.Radius(10),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(gearHoverBg), s.TextColor(s.Palette.Accent)),
	)
	menuPanelSt = s.Of(
		s.Background(s.Palette.Surface),
		s.BorderColor(s.Palette.Border),
		s.BorderWidth(1),
		s.Radius(10),
	)
	smallBadgeSt = s.Of(
		s.Position(s.Absolute),
		s.Top(-5),
		s.Right(-5),
		s.MinWidth(19),
		s.Height(19),
		s.Padding(0, 5),
		s.Radius(10),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.Palette.Danger),
		s.BorderWidth(1.5),
		s.BorderColor(badgeRingColor),
	)
	smallBadgeTextSt = s.Of(
		s.TextColor(s.RGB(255, 255, 255)),
		s.FontSize(10),
		s.FontWeight(s.Bold),
	)
	quickBadgeSt = s.Of(
		s.Position(s.Absolute),
		s.Left(14),
		s.Top(14),
		s.Width(20),
		s.Height(20),
		s.Radius(8),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.RGBA(255, 255, 255, 0.7)),
		s.Shadow(tileShadow),
	)
	quickBadgeTextSt = s.Of(
		s.TextColor(s.RGBA(0, 0, 0, 0.7)),
		s.FontSize(11),
		s.FontWeight(s.Bold),
	)
	toolbarSt = s.Of(
		s.Padding(8, 12),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)
	toolBtnSt = s.Of(
		s.Gap(6),
		s.Height(30),
		s.Padding(0, 10),
		s.Radius(8),
		s.Cursor(s.CursorPointer),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.Text),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Hex("#9e6752"))),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)
	toolIconBtnSt = s.Of(
		toolBtnSt,
		s.Width(30),
		s.Padding(0),
	)
	serviceDotSt = s.Of(
		s.Width(7),
		s.Height(7),
		s.Radius(4),
		s.Background(s.Palette.Accent),
	)
	serviceTitleSt = s.Of(
		s.TextColor(s.Palette.Text),
		s.FontSize(13),
		s.FontWeight(s.Semibold),
	)
	contentShellSt = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Padding(8, 8, 8, 0),
		s.Align(s.Stretch),
	)
	contentSt = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Align(s.Stretch),
		s.Radius(12),
		s.Overflow(s.Clip),
		s.BorderWidth(1),
		s.BorderColor(frameBorderColor),
		s.Background(s.Palette.Background),
		s.Shadow(frameShadow),
	)
	webviewWrapSt = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Padding(6),
		s.Align(s.Stretch),
		s.Background(s.Palette.Background),
	)
	webviewSt = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Radius(8),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)
	mutedSt = s.Of(
		s.TextColor(s.Palette.TextMuted),
		s.FontSize(12),
	)
	metaSt = s.Of(
		s.TextColor(s.Palette.TextMuted),
		s.FontSize(11),
	)
	statusBarSt = s.Of(
		s.Padding(5, 12),
		s.Gap(12),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	)
	setupErrorSt = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.MinHeight(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Padding(24),
	)
	setupErrorCardSt = s.Of(
		s.MaxWidth(520),
		s.Padding(24),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(12),
		s.Background(s.Hex("#20212b")),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(254, 215, 165, 0.45)),
	)
	statusDotSt = s.Of(
		s.Width(7),
		s.Height(7),
		s.Radius(4),
		s.Background(s.Palette.Success),
	)
	settingsCardSt = s.Of(
		s.Padding(12, 14),
		s.Gap(6),
		s.Radius(10),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	gearSVG     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.604.852.997 1.51 1H21a2 2 0 1 1 0 4h-.09c-.658.003-1.25.396-1.51 1z"/></svg>`))
	backSVG     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 18-6-6 6-6"/></svg>`))
	forwardSVG  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m9 18 6-6-6-6"/></svg>`))
	reloadSVG   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/></svg>`))
	muteSVG     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 5 6 9H2v6h4l5 4V5Z"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07"/></svg>`))
	unmuteSVG   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 5 6 9H2v6h4l5 4V5Z"/><line x1="22" y1="9" x2="16" y2="15"/><line x1="16" y1="9" x2="22" y2="15"/></svg>`))
	pauseSVG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/></svg>`))
	playSVG     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="6 4 20 12 6 20 6 4"/></svg>`))
	devToolsSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/></svg>`))
	copySVG     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="13" height="13" rx="2" ry="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>`))
)

func capatazTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = s.Hex("#37414b")
	t.Surface = s.Hex("#20212b")
	t.SurfaceHover = s.Hex("#534145")
	t.SurfacePressed = s.Hex("#433438")
	t.Border = s.RGBA(115, 118, 106, 0.45)
	t.BorderStrong = s.Hex("#73766a")
	t.Text = s.Hex("#f5ede2")
	t.TextMuted = s.Hex("#b6b9ae")
	t.Accent = s.Hex("#fed7a5")
	t.AccentHover = s.Hex("#ffe4bf")
	t.AccentPressed = s.Hex("#e5ba85")
	t.AccentText = s.Hex("#20212b")
	t.Danger = s.Hex("#b4182d")
	t.Warning = s.Hex("#fed7a5")
	t.Success = s.Hex("#8fa382")
	t.Selection = s.RGBA(254, 215, 165, 0.28)
	t.Focus = s.RGBA(254, 215, 165, 0.55)
	t.Scrollbar = s.RGBA(115, 118, 106, 0.45)
	t.Inverse = s.Hex("#f5ede2")
	t.InverseText = s.Hex("#20212b")
	t.Radius = 8
	return t
}
