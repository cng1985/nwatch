package auth

import (
	"encoding/json"
	"testing"
)

func TestLegacyRolesUpgradeToFiles(t *testing.T) {
	operatorBefore, err := json.Marshal(operatorPermsBeforeFiles())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(operatorBefore), legacyPermSets(RoleOperator)) {
		t.Fatal("operator defaults before files should upgrade")
	}
	operatorOld, err := json.Marshal(legacyOperatorPerms())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(operatorOld), legacyPermSets(RoleOperator)) {
		t.Fatal("operator defaults before containers should upgrade")
	}
	custom := append(operatorPermsBeforeFiles(), PermShellUse)
	raw, err := json.Marshal(custom)
	if err != nil {
		t.Fatal(err)
	}
	if matchesAnyLegacy(string(raw), legacyPermSets(RoleOperator)) {
		t.Fatal("customized operator should stay unchanged")
	}
	beforeDownload, err := json.Marshal(operatorPermsBeforeDownload())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(beforeDownload), legacyPermSets(RoleOperator)) {
		t.Fatal("operator defaults before download should upgrade")
	}
	current := operatorPerms()
	if !hasPerm(current, PermFilesRead) || !hasPerm(current, PermFilesWrite) || !hasPerm(current, PermDownloadRead) || !hasPerm(current, PermDownloadWrite) || hasPerm(current, PermShellUse) {
		t.Fatalf("operator %v", current)
	}
	viewer := viewerPerms()
	if !hasPerm(viewer, PermFilesRead) || hasPerm(viewer, PermFilesWrite) || !hasPerm(viewer, PermDownloadRead) || hasPerm(viewer, PermDownloadWrite) {
		t.Fatalf("viewer %v", viewer)
	}
	viewerDownload, err := json.Marshal(viewerPermsBeforeDownload())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(viewerDownload), legacyPermSets(RoleViewer)) {
		t.Fatal("viewer defaults before download should upgrade")
	}
	viewerBefore, err := json.Marshal(viewerPermsBeforeFiles())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(viewerBefore), legacyPermSets(RoleViewer)) {
		t.Fatal("viewer defaults before files should upgrade")
	}
}

func hasPerm(keys []string, want string) bool {
	for _, key := range keys {
		if key == want {
			return true
		}
	}
	return false
}
