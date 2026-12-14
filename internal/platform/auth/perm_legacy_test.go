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
	if !hasPerm(current, PermRemoteRead) || !hasPerm(current, PermRemoteWrite) || !hasPerm(current, PermRemoteUse) {
		t.Fatalf("operator remote %v", current)
	}
	if !hasPerm(current, PermDesktopRead) || !hasPerm(current, PermDesktopWrite) || !hasPerm(current, PermDesktopUse) {
		t.Fatalf("operator desktop %v", current)
	}
	currentRaw, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	if matchesAnyLegacy(string(currentRaw), legacyPermSets(RoleOperator)) {
		t.Fatal("current operator defaults must not be treated as a legacy snapshot")
	}
	beforeRemote, err := json.Marshal(operatorPermsBeforeRemote())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(beforeRemote), legacyPermSets(RoleOperator)) {
		t.Fatal("operator defaults before remote should upgrade")
	}
	beforeDesktop, err := json.Marshal(operatorPermsBeforeDesktop())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(beforeDesktop), legacyPermSets(RoleOperator)) {
		t.Fatal("operator defaults before desktop should upgrade")
	}
	viewer := viewerPerms()
	if !hasPerm(viewer, PermFilesRead) || hasPerm(viewer, PermFilesWrite) || !hasPerm(viewer, PermDownloadRead) || hasPerm(viewer, PermDownloadWrite) {
		t.Fatalf("viewer %v", viewer)
	}
	if !hasPerm(viewer, PermRemoteRead) || hasPerm(viewer, PermRemoteWrite) || hasPerm(viewer, PermRemoteUse) {
		t.Fatalf("viewer remote %v", viewer)
	}
	if !hasPerm(viewer, PermDesktopRead) || hasPerm(viewer, PermDesktopWrite) || hasPerm(viewer, PermDesktopUse) {
		t.Fatalf("viewer desktop %v", viewer)
	}
	viewerRemote, err := json.Marshal(viewerPermsBeforeRemote())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(viewerRemote), legacyPermSets(RoleViewer)) {
		t.Fatal("viewer defaults before remote should upgrade")
	}
	viewerDesktop, err := json.Marshal(viewerPermsBeforeDesktop())
	if err != nil {
		t.Fatal(err)
	}
	if !matchesAnyLegacy(string(viewerDesktop), legacyPermSets(RoleViewer)) {
		t.Fatal("viewer defaults before desktop should upgrade")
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
