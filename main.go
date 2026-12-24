package main

import (
	"embed"
	"log"

	"gitgummy/internal/github"
	"gitgummy/internal/recent"
	"gitgummy/internal/session"

	"github.com/wailsapp/wails/v3/pkg/application"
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

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "GitGummy",
		Width:  1200,
		Height: 760,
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

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
