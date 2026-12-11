//go:build windows

package files

import "golang.org/x/sys/windows"

func listSystemDrives() []Entry {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return []Entry{}
	}
	items := make([]Entry, 0, 4)
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		path := string(rune('A'+i)) + `:\`
		items = append(items, Entry{
			Name: driveLabel(path),
			Path: path,
			Dir:  true,
			Kind: "drive",
		})
	}
	return items
}

func extraHidden(path string) bool {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return false
	}
	return attrs&windows.FILE_ATTRIBUTE_HIDDEN != 0
}
