package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "listen address")
	cfgPath := flag.String("config", "gowin.json", "path to the JSON config file")
	dataPath := flag.String("data", "gowin-data.json", "path to the conversation store file")
	toolsPath := flag.String("tools", "tools.json", "path to the custom tools file")
	skillsDir := flag.String("skills", "skills", "directory of installable @-mention skills")
	pluginsDir := flag.String("plugins", "plugins", "directory of plugins")
	memoryPath := flag.String("memory", "memory.md", "path to the memory file")
	kbDir := flag.String("kb", "knowledge", "directory of knowledge bases")
	logPath := flag.String("log", "gowin.log", "path to the log file")
	workdir := flag.String("workdir", ".", "working directory for tools")
	noBrowser := flag.Bool("no-browser", false, "do not open the browser automatically")
	flag.Parse()

	wd, err := os.Getwd()
	if err != nil {
		log.Fatalf("get cwd: %v", err)
	}
	if *workdir == "." || *workdir == "" {
		*workdir = wd
	}
	*cfgPath = resolvePath(wd, *cfgPath)
	*dataPath = resolvePath(wd, *dataPath)
	*toolsPath = resolvePath(wd, *toolsPath)
	*skillsDir = resolvePath(wd, *skillsDir)
	*pluginsDir = resolvePath(wd, *pluginsDir)
	*memoryPath = resolvePath(wd, *memoryPath)
	*kbDir = resolvePath(wd, *kbDir)
	*logPath = resolvePath(wd, *logPath)

	if err := initLogging(*logPath); err != nil {
		log.Printf("warning: could not open log file: %v", err)
	}

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		log.Printf("warning: could not parse config %s: %v", *cfgPath, err)
		cfg = defaultConfig()
	}

	store, err := newStore(*dataPath)
	if err != nil {
		log.Fatalf("load store: %v", err)
	}

	baseTools, err := loadCustomTools(*toolsPath)
	if err != nil {
		log.Printf("warning: could not parse tools %s: %v", *toolsPath, err)
		baseTools = []CustomTool{}
	}

	pluginStatePath := resolvePath(wd, "plugins-state.json")
	srv := newServer(cfg, *cfgPath, *workdir, *toolsPath, *memoryPath, *kbDir, *skillsDir, *pluginsDir, pluginStatePath, store, baseTools)

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen on %s: %v", *addr, err)
	}

	url := fmt.Sprintf("http://%s/", ln.Addr().String())
	fmt.Printf("Gowin running at %s\n", url)
	logf("INFO", "server started addr=%s workdir=%s config=%s data=%s skills=%d tools=%d",
		*addr, *workdir, *cfgPath, *dataPath, len(srv.skills), len(srv.customTools))

	if !*noBrowser {
		openBrowser(url)
	}
	if err := http.Serve(ln, srv.routes()); err != nil {
		log.Fatalf("server: %v", err)
	}
}

func resolvePath(base, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("could not open browser automatically: %v", err)
	}
}
