package main

import (
	"embed"
	"log"
	"sync/atomic"
	"time"

	"gitgummy/internal/github"
	"gitgummy/internal/recent"
	"gitgummy/internal/session"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	recentStore := recent.NewStore("")
	githubStore := github.NewStore("")
	gitService := NewGitService(recentStore, session.NewStore(""))
	githubService := NewGitHubService(githubStore)

	app := application.New(application.Options{
		Name:        "GitGummy",
		Description: "GitGummy - Git Client",
		Services: []application.Service{
			application.NewService(gitService),
			application.NewService(githubService),
			application.NewService(&TerminalService{tokenFn: githubStore.Token}),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	gitService.SetRecentMenu(setupMacMenu(app, recentStore))

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:          "GitGummy",
		Width:          1200,
		Height:         760,
		Hidden:         true,
		EnableFileDrop: true,
		// No InvisibleTitleBarHeight: that native drag strip takes every click
		// in it and ignores the page, so tabs could not be dragged. The title
		// bar is marked draggable in CSS instead (--wails-draggable on .drag),
		// with its tabs and buttons excluded (.no-drag).
		Mac: application.MacWindow{
			// Combined with -tags private_mac_apis, MacBackdropTransparent disables
			// WKWebView's opaque white drawsBackground layer; NSWindow's solid
			// background colour is then synced to the user's active theme before Show().
			Backdrop: application.MacBackdropTransparent,
			TitleBar: application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(0, 0, 0),
		URL:              "/",
	})

	// Keep the window hidden until the frontend applies the saved theme colour to
	// both CSS and NSWindow and mounts the splash screen, with a generous fallback
	// timer so slow cold Vite dev-server startups never pop up an unstyled window.
	var windowShown atomic.Bool
	win.OnWindowEvent(events.Common.WindowShow, func(_ *application.WindowEvent) {
		windowShown.Store(true)
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
		win.SetBackgroundColour(application.NewRGB(0, 0, 0))
		time.AfterFunc(5*time.Second, func() {
			if !windowShown.Load() {
				win.Show()
			}
		})
	})

	win.OnWindowEvent(events.Common.WindowFilesDropped, func(ev *application.WindowEvent) {
		paths := ev.Context().DroppedFiles()
		target := ""
		if details := ev.Context().DropTargetDetails(); details != nil && details.Attributes != nil {
			target = details.Attributes["data-release-drop"]
		}

		// Anywhere outside a release dropzone, dropped folders are opened as repositories.
		if target == "" {
			if len(paths) > 0 {
				app.Event.Emit(eventRepoDropped, resolveDroppedRepos(paths))
			}
			return
		}

		files, warnings := github.InspectLocalFilesWithNotes(paths)
		if len(files) == 0 && len(warnings) == 0 {
			return
		}
		app.Event.Emit(eventReleaseFilesDropped, ReleaseFilesDroppedEvent{
			Target:   target,
			Files:    files,
			Warnings: warnings,
		})
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
