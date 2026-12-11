package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
)

func edit() ([]byte, error) {
	var name, path string
	for _, candidate := range []string{"nvim", "vim", "vi"} {
		p, err := exec.LookPath(candidate)
		if err == nil {
			name, path = candidate, p
			break
		}
	}
	if path == "" {
		return nil, errors.New("no editor found (nvim, vim, vi); use --stdin or --file")
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, errors.New("editing requires a terminal; use --stdin or --file")
	}
	defer tty.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	dir, err := os.MkdirTemp("", "quietseal-edit-*")
	if err != nil {
		return nil, errors.New("cannot create private editor directory")
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "message")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		return nil, err
	}

	if name == "vi" {
		version, err := exec.CommandContext(ctx, path, "--version").Output()
		if err != nil || !bytes.HasPrefix(version, []byte("VIM - Vi IMproved")) {
			return nil, errors.New("unsupported vi privacy options; use --stdin")
		}
	}
	args := []string{"-u", "NONE", "-i", "NONE", "-n"}
	if name != "nvim" {
		args = append(args, "-U", "NONE")
	}
	args = append(args, "--cmd", "set nomodeline noswapfile nobackup nowritebackup", "--cmd", "if exists('+undofile') | set noundofile | endif", "--", file)
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TERM=" + os.Getenv("TERM"), "LANG=" + os.Getenv("LANG"), "HOME=" + dir, "TMPDIR=" + dir,
		"XDG_CACHE_HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_STATE_HOME=" + dir, "XDG_DATA_HOME=" + dir}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	if cmd.Run() != nil {
		return nil, errors.New("editor canceled or rejected privacy options; use --stdin")
	}
	b, err := privateRead(file, maxPlain)
	if err == nil && len(b) == 0 {
		return nil, errors.New("empty editor buffer; canceled")
	}
	return b, err
}
