package main

import (
	"os"
	"path/filepath"
	"strings"
)

// commandDir returns the directory a command runs in: its 'dir', resolved
// against the main config's directory, or that directory if 'dir' isn't set.
func commandDir(dir, configDir string) string {
	if dir == "" {
		return configDir
	}
	return expandPath(dir, configDir)
}

// entrypointExecutable keeps an entrypoint such as ./scripts/run.sh relative
// to the main config's directory. exec would otherwise look for it in the
// command's 'dir'. Bare names such as bash are still found through PATH.
func entrypointExecutable(executable, configDir string) (string, error) {
	isBareName := filepath.Base(executable) == executable
	if isBareName || filepath.IsAbs(executable) || strings.HasPrefix(executable, "/") {
		return executable, nil
	}
	return filepath.Abs(filepath.Join(configDir, executable))
}

// relativeInvocationDir returns the path from the main config's directory to
// invocationDir, with forward slashes on every platform so that it works in
// bash and inside containers. It returns the absolute path when there is no
// relative one, as between two Windows drives.
func relativeInvocationDir(configDir, invocationDir string) (string, error) {
	absConfigDir, err := filepath.Abs(configDir)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(absConfigDir, invocationDir)
	if err != nil {
		// Rel only fails when the two have no common root.
		return filepath.ToSlash(invocationDir), nil
	}
	if !isOutside(relative) {
		return filepath.ToSlash(relative), nil
	}

	// A path that climbs with '..' is only right if no symlink is crossed on
	// the way, so work it out again from the real locations.
	realConfigDir, err := filepath.EvalSymlinks(absConfigDir)
	if err != nil {
		return "", err
	}
	realInvocationDir, err := filepath.EvalSymlinks(invocationDir)
	if err != nil {
		return "", err
	}
	relative, err = filepath.Rel(realConfigDir, realInvocationDir)
	if err != nil {
		return filepath.ToSlash(realInvocationDir), nil
	}
	return filepath.ToSlash(relative), nil
}

// isOutside reports whether a relative path starts by going up a directory.
func isOutside(relative string) bool {
	return relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// invocationDirVar returns the AHOY_CWD entry for a command's environment. It
// is always set, so a nested Ahoy never passes on its parent's value.
func (s *appState) invocationDirVar() string {
	const name = "AHOY_CWD="
	workingDir, err := os.Getwd()
	if err != nil {
		s.logger(logLevelWarn, "AHOY_CWD is empty because the current directory can't be read: "+sanitiseLogValue(err.Error()))
		return name
	}
	relative, err := relativeInvocationDir(s.srcDir, workingDir)
	if err != nil {
		s.logger(logLevelWarn, "AHOY_CWD is empty because the path from the config to the current directory can't be worked out: "+sanitiseLogValue(err.Error()))
		return name
	}
	return name + relative
}
