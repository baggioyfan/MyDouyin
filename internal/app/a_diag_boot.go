package app

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"time"
)

// diagBootPath is the app's own external files dir, readable over adb while
// the phone cannot run-as a release build. Only for the startup-hang
// diagnosis branch.
const diagBootPath = "/storage/emulated/0/Android/data/dev.margbug.mydouyin/files/boot.log"

// bootLog writes msg to the log (logcat through stderr) and to a file the
// Mac can read over adb.
func bootLog(msg string) {
	log.Print(msg)
	if f, err := os.OpenFile(diagBootPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05.000"), msg)
		f.Close()
	}
}

// diagDumpStacks periodically writes every goroutine's stack to a file,
// so a hung main goroutine does not hide where it is.
func diagDumpStacks() {
	for i := 0; i < 20; i++ {
		time.Sleep(2 * time.Second)
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		name := fmt.Sprintf("%s.stacks.%02d", diagBootPath, i)
		_ = os.WriteFile(name, buf[:n], 0o644)
	}
}

func init() {
	bootLog("boot: app package init")
	go diagDumpStacks()
}
