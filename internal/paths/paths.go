// Package paths finds the Victoria 3 install, its workshop folder and the user folder.
package paths

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const appID = "529340"

// UserDir is <Documents>/Paradox Interactive/Victoria 3, which holds crashes/ and mod/.
func UserDir() (string, error) {
	docs, err := documentsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(docs, "Paradox Interactive", "Victoria 3"), nil
}

var vdfPath = regexp.MustCompile(`"path"\s+"((?:[^"\\]|\\.)*)"`)

// Game returns the game folder (.../Victoria 3/game) and the workshop folder of the
// Steam library that has the game installed.
func Game() (gameDir, workshopDir string, err error) {
	root := steamRoot()
	libs := []string{root}
	if b, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf")); err == nil {
		for _, m := range vdfPath.FindAllStringSubmatch(string(b), -1) {
			libs = append(libs, strings.ReplaceAll(m[1], `\\`, `\`))
		}
	}
	for _, lib := range libs {
		game := filepath.Join(lib, "steamapps", "common", "Victoria 3", "game")
		if _, err := os.Stat(game); err == nil {
			return game, filepath.Join(lib, "steamapps", "workshop", "content", appID), nil
		}
	}
	return "", "", errors.New("Victoria 3 not found in any Steam library; pass -game and -workshop")
}
