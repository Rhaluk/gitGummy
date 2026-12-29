package main

import (
	"embed"
	"log"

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
		EnableFileDrop: true,
		// No InvisibleTitleBarHeight: that native drag strip takes every click
		// in it and ignores the page, so tabs could not be dragged. The title
		// bar is marked draggable in CSS instead (--wails-draggable on .drag),
		// with its tabs and buttons excluded (.no-drag).
		Mac: application.MacWindow{
			Backdrop: application.MacBackdropTranslucent,
			TitleBar: application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(15, 17, 23),
		URL:              "/",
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
