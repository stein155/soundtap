// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Command soundtap-root is the root helper soundtapd asks for the few things its own user
// may not do, and the step that starts soundtapd as that user (ADR 0066).
//
//	soundtap-root serve                     answer soundtapd on internal/rootd's socket
//	soundtap-root exec-soundtapd PATH ARGS  become soundtapd, with its capabilities, and run PATH
//	soundtap-root wifi-board                link the WiLink board configuration of this
//	                                        speaker's region under rootd.FirmwareDir (ADR 0047)
//	soundtap-root bose-retry                remove Bose's updater retry when it points at SoundTap
//
// init.d/soundtap runs all four as root, wifi-board once before it loads the WiLink driver
// and bose-retry once on every boot, before soundtapd.
// None takes a path or a command from soundtapd.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/childproc"
	"github.com/stein155/soundtap/app/internal/rootd"
	"github.com/stein155/soundtap/app/internal/wifi"
)

// The user soundtapd runs as and the group it has besides its own: audio for the source
// bus FIFO (ADR 0066).
const (
	daemonUser  = "soundtapd"
	daemonGroup = "audio"
)

// The arguments each subcommand needs: the program and the subcommand, and for
// exec-soundtapd also the PATH it becomes.
const (
	argsSubcommand = 2
	argsExec       = 3
)

const (
	exitFailed = 1
	exitUsage  = 2
)

// stateDirMode lets soundtapd's group into rootd's directory and no one else.
const stateDirMode = 0o750

// printenvWait bounds one fw_printenv of wifi-board, so a wedged NAND read cannot hold the
// boot.
const printenvWait = 10 * time.Second

func main() {
	os.Exit(run())
}

// run is the command; it returns the process's exit code.
func run() int {
	if len(os.Args) < argsSubcommand {
		return usage()
	}

	switch os.Args[1] {
	case "serve":
		return serve()
	case "exec-soundtapd":
		if len(os.Args) < argsExec {
			return usage()
		}

		env := append(os.Environ(), rootd.EnvVar+"="+rootd.DefaultSocket)
		groups := []string{daemonGroup}
		err := childproc.ExecAs(daemonUser, groups, childproc.SoundtapdCaps, os.Args[2], os.Args[2:], env)
		fmt.Fprintln(os.Stderr, "soundtap-root: exec-soundtapd:", err)

		return exitFailed
	case "wifi-board":
		return wifiBoard()
	case "bose-retry":
		return boseRetry()
	default:
		return usage()
	}
}

func usage() int {
	fmt.Fprintln(os.Stderr, "usage: soundtap-root serve | exec-soundtapd PATH [ARGS...] | wifi-board | bose-retry")

	return exitUsage
}

func serve() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("comp", "soundtap-root")
	if os.Geteuid() != 0 {
		log.Error("must run as root")

		return 1
	}

	uid, gid, err := childproc.Lookup(daemonUser)
	if err != nil {
		log.Error("no soundtapd user", "err", err)

		return 1
	}

	err = os.MkdirAll(rootd.Dir, stateDirMode)
	if err != nil {
		log.Error("state directory", "err", err)

		return 1
	}

	listener, err := rootd.Listen(rootd.DefaultSocket, int(gid))
	if err != nil {
		log.Error("listen", "err", err)

		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	log.Info("listening", "socket", rootd.DefaultSocket, "uid", uid)

	err = rootd.NewServer(log, int(uid), int(gid)).Serve(ctx, listener)
	if err != nil {
		log.Error("serve", "err", err)

		return 1
	}

	return 0
}

// wifiBoard links the WiLink board configuration of this speaker's region under
// rootd.FirmwareDir. The region is a decision, so Go makes it (ADR 0115); the init script
// only runs this and then loads the driver. A region that does not read is DF, the image's
// default, and still a success.
func wifiBoard() int {
	paths := wifi.DefaultPaths()

	reg, err := wifi.BoardConfig(&paths, rootd.FirmwareDir, func(cfg string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), printenvWait)
		defer cancel()

		return exec.CommandContext(ctx, "fw_printenv", "-c", cfg).Output()
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "soundtap-root: wifi-board:", err)

		return exitFailed
	}

	fmt.Printf("soundtap-root: WiLink board configuration %s (country %s)\n", reg.Region, reg.Country)

	return 0
}
