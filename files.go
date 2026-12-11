package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const maxPlain = 1 << 20
const maxWire = 2 << 20

func limited(r io.Reader, n int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, n+1))
	if err != nil {
		return nil, errors.New("input read failed")
	}
	if int64(len(b)) > n {
		return nil, fmt.Errorf("input exceeds %d bytes", n)
	}
	return b, nil
}

func input(name string, stdin io.Reader, n int64) ([]byte, error) {
	if name == "-" {
		return limited(stdin, n)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, errors.New("cannot open input file")
	}
	defer f.Close()
	return limited(f, n)
}

// Finish and sync the complete file before making its destination name visible.
func publish(name string, data []byte, replace bool) error {
	dir := filepath.Dir(name)
	f, err := os.CreateTemp(dir, ".quietseal-*")
	if err != nil {
		return errors.New("cannot create file in destination directory")
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.New("file write failed")
	}
	if replace {
		err = os.Rename(tmp, name)
	} else {
		err = os.Link(tmp, name)
	}
	if errors.Is(err, os.ErrExist) {
		return errors.New("destination exists; refusing to overwrite")
	}
	if err != nil {
		return errors.New("cannot publish destination file")
	}
	d, err := os.Open(dir)
	if err != nil {
		return errors.New("file was published but directory sync failed")
	}
	defer d.Close()
	if d.Sync() != nil {
		return errors.New("file was published but directory sync failed")
	}
	return nil
}

func homeDir() (string, error) {
	if s := os.Getenv("QUIETSEAL_HOME"); s != "" {
		if !filepath.IsAbs(s) {
			return "", errors.New("QUIETSEAL_HOME must be an absolute path")
		}
		return s, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "quietseal"), nil
}

func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return errors.New("cannot create private state directory")
	}
	var st unix.Stat_t
	if unix.Lstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&0077 != 0 || st.Uid != uint32(os.Geteuid()) {
		return errors.New("state directory must be private, owned by this user, and not a symlink")
	}
	return nil
}

// Serialize state transitions across separate CLI invocations. The kernel
// releases the lock even when the process is killed.
func locked(root, role string, fn func(string) error) error {
	if err := privateDir(root); err != nil {
		return err
	}
	dir := filepath.Join(root, role)
	if err := privateDir(dir); err != nil {
		return err
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		return errors.New("cannot lock state directory")
	}
	defer unix.Flock(int(f.Fd()), unix.LOCK_UN)
	return fn(dir)
}

func privateRead(path string, max int64) ([]byte, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, os.ErrNotExist
		}
		return nil, errors.New("cannot open private state file")
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0077 != 0 || st.Uid != uint32(os.Geteuid()) {
		return nil, errors.New("invalid state file permissions or type")
	}
	return limited(f, max)
}
