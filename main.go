package main

import (
	"fmt"
	"log"
	"os"
	"runtime/debug"
	"time"

	"douyin/internal/app"
)

// bootLog writes msg to the log (logcat through stderr) and to a file adb
// can read while the phone cannot run-as a release build. Only for the
// startup-hang diagnosis branch.
func bootLog(msg string) {
	log.Print(msg)
	if f, err := os.OpenFile("/storage/emulated/0/Android/data/dev.margbug.mydouyin/files/boot.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05.000"), msg)
		f.Close()
	}
}

func main() {
	bootLog("boot: main enter")
	app.InitPluginHostVersion()
	bootLog("boot: main host version set")
	// SetMemoryLimit bounds peak footprint and nudges the scavenger after bursty
	// cover or JSON decodes, while GOGC=75 avoids parallel GC mark storms on
	// 100+ MB multi-tab/moejs live heaps (which GOGC=25 triggers frequently).
	debug.SetGCPercent(75)
	debug.SetMemoryLimit(256 << 20)
	app.InitRuntimePaths()
	bootLog("boot: main paths")
	app.ProtectLogins()
	bootLog("boot: main logins")
	if code, handled := app.RunCLI(os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	bootLog("boot: main cli")
	if err := app.Run(); err != nil {
		log.Printf("douyin: fatal: %v", err)
		showStartupError(formatStartupError(err, app.LogFile()))
		log.Print("douyin: exit process-ending")
		exit(1)
	}
	log.Print("douyin: exit process-ending")
	exit(0)
}

func formatStartupError(err error, logPath string) string {
	if logPath == "" {
		return fmt.Sprintf("MyDouyin 启动失败：\n%v", err)
	}
	return fmt.Sprintf("MyDouyin 启动失败：\n%v\n\n日志文件：%s", err, logPath)
}
