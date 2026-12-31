// SRT Bridge: receives SRT streams as a listener and hands them out again as
// a listener, all on one UDP port. The stream ID says which place a device
// talks to; a matrix decides what goes out on "<id>*forward".
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const version = "1.0.16"

func main() {
	headless := flag.Bool("headless", false, "run without the window (the interface stays reachable in a browser)")
	defCfg, defLog := dataPaths()
	cfgPath := flag.String("config", defCfg, "configuration file")
	logPath := flag.String("log", defLog, "log file; \"-\" writes to the console")
	flag.Parse()
	configFile, logPathUsed = *cfgPath, *logPath
	if abs, err := filepath.Abs(configFile); err == nil {
		configFile = abs
	}
	if abs, err := filepath.Abs(logPathUsed); err == nil && logPathUsed != "-" {
		logPathUsed = abs
	}

	if *logPath != "-" {
		// Size, repeats and age of the log stay within limits, also while the bridge runs (logfile.go).
		if lf, err := openLogFile(*logPath); err == nil {
			log.SetOutput(lf)
		}
	}
	log.Printf("SRT Bridge %s starting", version)
	keepAwake()

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		fatal("The configuration could not be read:\n" + err.Error())
	}

	webLn, err := listenWeb(cfg.WebAddr)
	if err != nil {
		webLn = webTaken(cfg.WebAddr, err) // already_darwin.go: another SRT Bridge, or another program
	}

	hub := newHub(cfg, *cfgPath)
	if cfg.restored != "" {
		hub.note("%s", cfg.restored)
	}
	hub.start()
	go hub.statsLoop()
	go watchSystem()
	// Remote access: the certificate sits next to config.json.
	reopen.start(filepath.Dir(configFile))
	updates.start(filepath.Dir(configFile), "bridge", hub.connCount)
	remote := newRemote(hub, filepath.Dir(configFile))
	output := newOutput(hub)
	whip := newWhip(hub)
	web := newWebServer(hub, remote, output, whip)
	remote.inner = web
	remote.sync()
	go remote.loop()
	go func() {
		if err := http.Serve(webLn, localOnly(web)); err != nil {
			log.Printf("web server stopped: %v", err)
		}
	}()
	// Bridge Output reads the bridge, so it is looked after once the interface answers.
	go output.loop()
	go whip.loop()

	url := "http://" + webLn.Addr().String() + "/"
	log.Printf("interface on %s", url)
	// The macOS app ends the bridge from its Quit handler (it exits right after),
	// «Quit bridge» in the interface (quit.go) in every mode, headless as well.
	var ending sync.Once
	endBridge = func() {
		ending.Do(func() {
			whip.shutdown()
			output.shutdown()
			remote.stop()
			hub.stop()
			time.Sleep(200 * time.Millisecond) // let the goodbye packets leave
			srtCleanup()                       // libsrt's threads must not run into the process exit
			log.Print("SRT Bridge ends")
		})
	}
	if *headless {
		// Started at login (LaunchAgent) or by hand without a window: logout, launchd and kill send SIGTERM.
		// Every connection is closed cleanly then, as with Quit.
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		log.Printf("%v: ending", <-sig)
		endBridge()
		return
	}
	runWindow(url, hub)
	endBridge()
}

// endBridge stops everything before the program exits (set in main).
var endBridge = func() {}

func fatal(msg string) {
	log.Print(msg)
	showError(msg)
	os.Exit(1)
}
