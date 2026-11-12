package logger

import (
	"fmt"
	"os"
)

const LogToFile = false

const (
	// Logs mutexes, conditions, semaphores, etc.
	LogSyncing = false

	// Logs syncing timeouts, attempts, etc.
	LogSyncingFail = false

	// Logs when thread goes to sleep.
	LogSleep = false

	// Logs memory allocations.
	LogAlloc = false

	// Logs filesystem operations.
	LogFilesystem = false

	// Logs graphics & video driver functions.
	LogGraphics = false

	// Logs vulkan rendering.
	LogRenderer = false

	// Logs vulkan pseudo commands (waits, writes, etc).
	LogRendererInternal = false

	// Logs shader disassembly, writes dumps and runs external SPIR-V validation.
	LogShaders = false

	// Logs things that clutter log (value returns, etc).
	LogMisc = false

	// Logs error returns (can't ignore them forever).
	LogErrorRet = false

	// Logs when jumping to a guest exception handler
	LogExceptions = true
)

const (
	FiosDebugMode = false

	GameDebugMode = false
)

var LogFile *os.File

func StartLogging() {
	if !LogToFile {
		return
	}
	var err error
	LogFile, err = os.Create("sharkie.log")
	if err != nil {
		panic(err)
	}
}

func StopLogging() {
	if LogFile == nil {
		return
	}
	file := LogFile
	LogFile = nil
	if err := file.Close(); err != nil {
		panic(err)
	}
}

func CleanupAndExit() {
	fmt.Println("Exiting...")
	StopProfiling()
	StopLogging()
	os.Exit(0)
}

func Print(a ...any) {
	message := fmt.Sprint(a...)
	fmt.Print(message)
	if LogToFile && LogFile != nil {
		if _, err := LogFile.Write([]byte(message)); err != nil {
			panic(err)
		}
	}
}

func Printf(format string, a ...any) {
	message := fmt.Sprintf(format, a...)
	fmt.Print(message)
	if LogToFile && LogFile != nil {
		if _, err := LogFile.Write([]byte(message)); err != nil {
			panic(err)
		}
	}
}

func Println(a ...any) {
	message := fmt.Sprintln(a...)
	fmt.Print(message)
	if LogToFile && LogFile != nil {
		if _, err := LogFile.Write([]byte(message)); err != nil {
			panic(err)
		}
	}
}
