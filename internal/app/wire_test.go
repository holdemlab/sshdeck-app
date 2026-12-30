package app_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// Golden wire format: example messages, byte for byte.
func TestWireFormatGolden(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		v    any
		want string
	}{
		"info": {app.SessionInfo{ID: 3, Kind: "shell", Name: "web-01", ConfigID: "prod/web-01", State: "connecting", Route: "demo@127.0.0.1", Cols: 80, Rows: 24, Att: 7},
			`{"id":3,"kind":"shell","name":"web-01","configId":"prod/web-01","state":"connecting","reason":"","route":"demo@127.0.0.1","cols":80,"rows":24,"offset":0,"connFrom":0,"att":7,"color":"","prompt":null,"parent":0}`},
		"output": {app.SessionEvent{ID: 3, Att: 7, Kind: "output", Offset: 1024, Data: "aGk="},
			`{"id":3,"att":7,"kind":"output","offset":1024,"data":"aGk="}`},
		"prompt": {app.SessionEvent{ID: 3, Att: 7, Kind: "prompt", Prompt: &app.Prompt{ID: 5, Text: "demo@127.0.0.1's password: ", Kind: "secret"}},
			`{"id":3,"att":7,"kind":"prompt","offset":0,"prompt":{"id":5,"text":"demo@127.0.0.1's password: ","echo":false,"kind":"secret"}}`},
		"no listed key": {app.KeyPick{File: "id", Name: "id", Choice: true},
			`{"file":"id","name":"id","choice":true,"existing":null}`},
	} {
		got, err := json.Marshal(c.v)
		check(t, err)
		if string(got) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

func TestJSONFieldNames(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		v    any
		keys string
	}{
		"Settings":      {app.Settings{}, "language theme fontSize scrollback connectTimeout keepalive useAgent rememberPasswords identities shell fontFamily sidebarWidth sidebarCollapsed hotkeys wheelZoom checkUpdates programClipboard editor terminalScheme recentSchemes customThemes customSchemes"},
		"AppTheme":      {app.AppTheme{}, "id name base tokens"},
		"TermScheme":    {app.TermScheme{}, "id name category colors"},
		"SettingsState": {app.SettingsState{}, "settings language"},
		"Boot":          {app.Boot{}, "platform version developer projectUrl settings language tree sessions localShell canPickFile canPickFolder canUpdate importOffer warnings defaults"},
		"Defaults":      {app.Defaults{}, "user port jump identity color"},
		"SessionNode":   {app.SessionNode{}, "id name path host defaults command forwards note target color jumpUsers"},
		"FolderNode":    {app.FolderNode{}, "name path defaults color collapsed jumpUsers folders sessions"},
		"Tree":          {app.Tree{}, "root error"},
		"SessionEdit":   {app.SessionEdit{}, "oldId folder name host user port jump identity color command forwards note"},
		"FolderEdit":    {app.FolderEdit{}, "oldPath name color"},
		"AttachResult":  {app.AttachResult{}, "att info"},
		"ForwardInfo":   {app.ForwardInfo{}, "spec describe kind wanted state error addr active total bytes public"},
		"KeyInfo":       {app.KeyInfo{}, "name path type fingerprint publicLine encrypted managed default linked missing"},
		"KeyPick":       {app.KeyPick{}, "file name choice existing"},
		"InstallResult": {app.InstallResult{}, "added key"},
		"KnownHost":     {app.KnownHost{}, "host type fingerprint"},
		"ExportResult":  {app.ExportResult{}, "name saved fetch keys externalKeys"},
		"BackupFile":    {app.BackupFile{}, "name size"},
		"BackupPreview": {app.BackupPreview{}, "created platform app folders sessions knownHosts keys missingKeys externalKeys"},
		"SchemeFile":    {app.SchemeFile{}, "name text"},
		"SavedFile":     {app.SavedFile{}, "name saved fetch"},
		"UpdateInfo":    {app.UpdateInfo{}, "available version inPlace package"},
		"ImportResult":  {app.ImportResult{}, "sessions renamed knownHosts hostConflicts keys missingKeys jumpFromDevice keysFolder"},
		"BackupFolder":  {app.BackupFolder{}, "path"},

		"FileSearchResult": {app.FileSearchResult{}, "hits truncated timedOut partial"},
		"FileHit":          {app.FileHit{}, "path line text"},
		"FolderList":       {app.FolderList{}, "dir parent folders truncated"},
		"FileQuery": {app.FileQuery{}, "dir ignore name recursive followLinks pattern nameCase skipHidden " +
			"content words regex contentCase firstHit nameCharsets contentCharsets"},
	} {
		raw, err := json.Marshal(c.v)
		check(t, err)
		var m map[string]any
		check(t, json.Unmarshal(raw, &m))
		var got []string
		for k := range m {
			got = append(got, k)
		}
		want := strings.Fields(c.keys)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s keys = %v, want %v", name, got, want)
		}
	}
}

// Every exported method is callable from JavaScript, so the set is closed.
func TestExportedMethodSet(t *testing.T) {
	t.Parallel()
	want := strings.Fields(`Boot SaveSettings ForgetSecrets
		Tree SaveSession DeleteSession SaveFolder DeleteFolder SetCollapsed ImportSessions
		Connect OpenLocal Sessions Attach Detach DetachAll Ack Write Resize Answer CancelPrompt Reconnect Disconnect CloseSession
		Forwards AddForward ToggleForward RemoveForward
		Keys GenerateKey ImportKey PickKeyFile AddKeyFile CancelKeyFile RenameKey DeleteKey SetKeyDefault InstallKey UseKey KnownHosts ForgetHost SetStatusBar SetSidebar SetFontSize
		ExportBackup OpenBackup UnlockBackup PickBackupFolder ImportBackup CloseBackup Fonts ClearOutput SaveLog
		FindFiles CancelFindFiles ListFolders
		TmuxHistory
		OpenEditor
		ImportSchemeFile ExportScheme
		OpenProject CheckUpdate AutoCheckUpdate InstallUpdate OpenRelease
		ServiceShutdown`)
	typ := reflect.TypeOf(&app.Service{})
	var got []string
	for i := range typ.NumMethod() {
		got = append(got, typ.Method(i).Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("exported methods:\n got %v\nwant %v", got, want)
	}
}

func TestShutdown(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.open(f.add("a", newServer(t, nil)))
	check(t, f.svc.ServiceShutdown())
	check(t, f.svc.ServiceShutdown())
	if all := must(f.svc.Sessions())(t); len(all) != 0 {
		t.Errorf("sessions = %+v", all)
	}
	_, err := f.svc.Connect("a", false, false)
	wantCode(t, err, app.CodeInternal)
}
