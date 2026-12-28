package main

import (
	"path/filepath"
	"runtime"

	"gitgummy/internal/recent"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventRepoSelect    = "repo:select"
	eventRepoOpen      = "repo:open"
	eventRepoDropped   = "repo:dropped"
	eventRecentUpdated = "recent:updated"
)

// setupMacMenu configures the global macOS menu bar with File -> Open Recent.
// On non-macOS platforms, Open Recent is rendered inside the app's own top-left bar.
func setupMacMenu(app *application.App, store *recent.Store) *application.Menu {
	if runtime.GOOS != "darwin" || app == nil {
		return nil
	}

	appMenu := application.DefaultApplicationMenu()
	var fileMenu *application.Menu
	if fileItem := appMenu.FindByLabel("File"); fileItem != nil {
		fileMenu = fileItem.GetSubmenu()
	}
	if fileMenu == nil {
		fileMenu = appMenu.AddSubmenu("File")
	}

	fileMenu.AddSeparator()
	fileMenu.Add("Open Repository...").
		SetAccelerator("CmdOrCtrl+O").
		OnClick(func(_ *application.Context) {
			app.Event.Emit(eventRepoSelect, "")
		})

	recentMenu := fileMenu.AddSubmenu("Open Recent")
	rebuildRecentMenu(app, recentMenu, store)

	app.Menu.Set(appMenu)
	return recentMenu
}

func rebuildRecentMenu(app *application.App, recentMenu *application.Menu, store *recent.Store) {
	if recentMenu == nil || store == nil {
		return
	}

	recentMenu.Clear()
	items := store.List()
	if len(items) == 0 {
		recentMenu.Add("No Recent Repositories").SetEnabled(false)
	} else {
		for _, repoPath := range items {
			p := repoPath
			label := filepath.Base(p) + " — " + p
			recentMenu.Add(label).OnClick(func(_ *application.Context) {
				if app != nil {
					app.Event.Emit(eventRepoOpen, p)
				}
			})
		}
		recentMenu.AddSeparator()
		recentMenu.Add("Clear Menu").OnClick(func(_ *application.Context) {
			cleared := store.Clear()
			rebuildRecentMenu(app, recentMenu, store)
			if app != nil {
				app.Event.Emit(eventRecentUpdated, cleared)
			}
		})
	}

	if app != nil {
		if appMenu := app.Menu.GetApplicationMenu(); appMenu != nil {
			appMenu.Update()
		}
	}
}
