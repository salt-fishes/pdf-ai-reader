package main

import (
	"log"
	"strings"

	"github.com/egoist/mygo"
)

func mygoAppPathUserData() (string, error) {
	return mygo.App.Path(mygo.PathUserData)
}

func main() {
	app := mygo.App
	if mygo.IsDev() {
		app.SetName("Wenshu Dev")
	} else {
		app.SetName("Wenshu")
	}
	if !app.RequestSingleInstanceLock() {
		return
	}

	provider := &Provider{}
	mcp := &Mcp{}
	chat := &Chat{provider: provider, mcp: mcp}
	desktop := &Desktop{}
	ocr := &Ocr{}
	mygo.Bind(provider, chat, mcp, desktop, ocr)

	app.SetOpenFileExtensions("pdf")
	app.OnOpenFile(func(path string) {
		desktop.handleOpenFile(path)
	})
	app.OnSecondInstance(func(args []string, workingDir string) {
		desktop.handleSecondInstance(args, workingDir)
	})

	app.WhenReady(func() {
		version := strings.TrimPrefix(strings.TrimSpace(app.Version()), "v")
		if version != "" {
			appVersion = version
		}
		dir, err := userDataDir()
		if err != nil {
			log.Printf("wenshu: cannot resolve user data dir: %v", err)
		} else {
			provider.setDir(dir)
			mcp.setDir(dir)
			ocr.setDir(dir)
		}
		desktop.createMainWindow()
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
