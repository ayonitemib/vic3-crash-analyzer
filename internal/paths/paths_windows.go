package paths

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// documentsDir asks Windows rather than assuming %USERPROFILE%\Documents, which is
// wrong when Documents is redirected (OneDrive, another drive).
func documentsDir() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
}

func steamRoot() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if p, _, err := k.GetStringValue("SteamPath"); err == nil && p != "" {
			return p
		}
	}
	return `C:\Program Files (x86)\Steam`
}
