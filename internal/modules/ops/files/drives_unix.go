//go:build !windows

package files

func listSystemDrives() []Entry {
	return []Entry{{
		Name: "根目录",
		Path: "/",
		Dir:  true,
		Kind: "drive",
	}}
}

func extraHidden(string) bool { return false }
