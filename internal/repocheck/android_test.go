package repocheck_test

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	app     = "build/android/app/"
	mainDir = app + "src/main/"
	javaDir = mainDir + "java/com/wails/app/"
	res     = mainDir + "res/"
	android = "http://schemas.android.com/apk/res/android"
	tools   = "http://schemas.android.com/tools"
)

type node struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []node     `xml:",any"`
	Text     string     `xml:",chardata"`
}

func parseXML(t *testing.T, path string) node {
	t.Helper()
	var n node
	if err := xml.Unmarshal([]byte(read(t, path)), &n); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return n
}

func (n node) attr(space, name string) string {
	for _, a := range n.Attrs {
		if a.Name.Space == space && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n node) all(tag string) []node {
	var out []node
	for _, c := range n.Children {
		if c.XMLName.Local == tag {
			out = append(out, c)
		}
		out = append(out, c.all(tag)...)
	}
	return out
}

func methodBody(t *testing.T, src, name string) string {
	t.Helper()
	loc := regexp.MustCompile(name + `\s*\([^)]*\)\s*\{`).FindStringIndex(src)
	if loc == nil {
		t.Fatalf("no method %s", name)
	}
	depth := 1
	for i := loc[1]; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return src[loc[1]:i]
			}
		}
	}
	t.Fatalf("unbalanced braces in %s", name)
	return ""
}

// The Wails v3.2.0 main-thread queue bug.
func TestMainThreadCallbackIsNeverDropped(t *testing.T) {
	t.Parallel()
	raw := read(t, javaDir+"WailsBridge.java")
	body := methodBody(t, code(raw), "void runOnMainThread")
	if strings.Contains(body, "initialized") {
		t.Errorf("runOnMainThread still checks initialized: %s", body)
	}
	contains(t, "runOnMainThread", body, "nativeMainThreadCallback(callbackID)")
	contains(t, "WailsBridge.java (comment naming the bug)", raw, "3.2.0")
}

// No payload in the log.
func TestBridgeLogsNoPayload(t *testing.T) {
	t.Parallel()
	lengths := regexp.MustCompile(`\b(payload|message)\.length\(\)`)
	leak := regexp.MustCompile(`Log\.\w\([^;]*\+\s*(payload|message)\b`)
	for _, name := range []string{"WailsBridge.java", "WailsJSBridge.java"} {
		for i, line := range strings.Split(read(t, javaDir+name), "\n") {
			if leak.MatchString(lengths.ReplaceAllString(line, "0")) {
				t.Errorf("%s:%d logs a payload: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// The package name, SDK levels, version and architecture of the APK.
func TestGradle(t *testing.T) {
	t.Parallel()
	g := code(read(t, app+"build.gradle"))
	matches(t, "build.gradle", g,
		`namespace\s*=?\s*['"]com\.wails\.app['"]`,
		`applicationId\s*=?\s*['"]io\.github\.holdemlab\.sshdeck['"]`,
		`minSdk\s*=?\s*35\b`, `targetSdk\s*=?\s*36\b`, `compileSdk\s*=?\s*36\b`,
		`versionCode\s*=?\s*1\b`, `versionName\s*=?\s*['"]0\.1\.0['"]`,
		`abiFilters\s*=?\s*['"]arm64-v8a['"]\s*(\n|$)`)
	// a release is stamped through project properties, after the defaults of a
	// local build, and the debug fallback of the signing stays
	matches(t, "build.gradle", g,
		`versionName\s*=\s*"0\.1\.0"\s*if\s*\(project\.hasProperty\('appVersionName'\)\)\s*\{\s*`+
			`versionCode\s*=\s*project\.property\('appVersionCode'\)\s+as\s+Integer\s*`+
			`versionName\s*=\s*project\.property\('appVersionName'\)\s*\}`,
		`signingConfig\s*=\s*hasKeystore\s*\?\s*signingConfigs\.release\s*:\s*signingConfigs\.debug`)
}

func manifest(t *testing.T) node { return parseXML(t, mainDir+"AndroidManifest.xml") }

// The permissions of the app, with their list as a golden file.
func TestManifestPermissions(t *testing.T) {
	t.Parallel()
	var kept, removed []string
	for _, p := range manifest(t).all("uses-permission") {
		if p.attr(tools, "node") == "remove" {
			removed = append(removed, p.attr(android, "name"))
		} else {
			kept = append(kept, p.attr(android, "name"))
		}
	}
	slices.Sort(kept)
	slices.Sort(removed)
	want, err := os.ReadFile("testdata/android_permissions.golden")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(kept, "\n") + "\n"; got != string(want) {
		t.Errorf("permissions:\n%swant:\n%s", got, want)
	}
	if !slices.Equal(removed, []string{"android.permission.USE_BIOMETRIC", "android.permission.USE_FINGERPRINT"}) {
		t.Errorf("removed permissions = %v", removed)
	}
}

func TestManifestApplication(t *testing.T) {
	t.Parallel()
	m := manifest(t)
	if q := m.all("queries"); len(q) != 0 {
		t.Error("<queries> is still there")
	}
	a := m.all("application")[0]
	if a.attr(android, "allowBackup") != "false" || a.attr(android, "dataExtractionRules") != "@xml/data_extraction_rules" {
		t.Errorf("application attributes = %v", a.Attrs)
	}
	services := a.all("service")
	if len(services) != 1 {
		t.Fatalf("services = %d", len(services))
	}
	s := services[0]
	if s.attr(android, "foregroundServiceType") != "specialUse" || s.attr(android, "exported") != "false" {
		t.Errorf("service = %v", s.Attrs)
	}
	props := s.all("property")
	if len(props) != 1 || props[0].attr(android, "name") != "android.app.PROPERTY_SPECIAL_USE_FGS_SUBTYPE" ||
		props[0].attr(android, "value") != "Keeps interactive SSH sessions connected while the app is in the background" {
		t.Errorf("service property = %+v", props)
	}
	if len(a.all("activity")) != 1 || a.all("activity")[0].attr(android, "name") != ".MainActivity" || len(a.all("provider")) != 1 {
		t.Error("the activity or the FileProvider changed")
	}
}

// Nothing of the app goes into a cloud backup or a device transfer.
func TestDataExtractionRules(t *testing.T) {
	t.Parallel()
	r := parseXML(t, res+"xml/data_extraction_rules.xml")
	for _, section := range []string{"cloud-backup", "device-transfer"} {
		s := r.all(section)
		if len(s) != 1 {
			t.Fatalf("no <%s>", section)
		}
		var domains []string
		for _, e := range s[0].all("exclude") {
			if e.attr("", "path") != "." {
				t.Errorf("%s: path = %q", section, e.attr("", "path"))
			}
			domains = append(domains, e.attr("", "domain"))
		}
		slices.Sort(domains)
		if !slices.Equal(domains, []string{"database", "external", "file", "root", "sharedpref"}) {
			t.Errorf("%s excludes %v", section, domains)
		}
		if len(s[0].all("include")) != 0 {
			t.Errorf("%s includes something", section)
		}
	}
}

// The service that keeps sessions alive has the right type and is not restarted.
func TestForegroundService(t *testing.T) {
	t.Parallel()
	s := code(read(t, javaDir+"WailsForegroundService.java"))
	contains(t, "WailsForegroundService.java", s, "ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE", `"Active sessions"`, "START_NOT_STICKY")
	for _, bad := range []string{"DATA_SYNC", "START_STICKY"} {
		if strings.Contains(s, bad) {
			t.Errorf("WailsForegroundService.java still has %s", bad)
		}
	}
}

// The app name and the colours of the system bars.
func TestAndroidResources(t *testing.T) {
	t.Parallel()
	for _, s := range parseXML(t, res+"values/strings.xml").all("string") {
		if s.attr("", "name") == "app_name" && s.Text != "sshdeck" {
			t.Errorf("app_name = %q", s.Text)
		}
	}
	contains(t, "strings.xml", read(t, res+"values/strings.xml"), `name="app_name"`)
	contains(t, "colors.xml or themes.xml", strings.ToUpper(read(t, res+"values/colors.xml")+read(t, res+"values/themes.xml")), "#1E1E2E")
	contains(t, "themes.xml", read(t, res+"values/themes.xml"), "android:statusBarColor", "android:navigationBarColor")
}

// Saving a backup through the system's "create document" screen.
func TestSaveDocumentBridge(t *testing.T) {
	t.Parallel()
	s := code(read(t, javaDir+"MainActivity.java"))
	contains(t, "MainActivity.java", s, "ACTION_CREATE_DOCUMENT", `"sshdeckAndroid"`, "addJavascriptInterface",
		"saveDocument", `startsWith("/backup/")`, "onSaveInstanceState")

	// "wt" truncates: a longer file that is replaced keeps no tail
	contains(t, "MainActivity.java", s, `openOutputStream(uri, "wt")`)
	if strings.Contains(s, "openOutputStream(uri)") {
		t.Error("the document is opened without truncation")
	}
	// a document is deleted only when writing it failed: otherwise it may be a
	// file the user already had
	write := methodBody(t, s, "writeDocument")
	if n := strings.Count(s, "deleteDocument"); n != 1 {
		t.Errorf("deleteDocument occurs %d times", n)
	}
	if out, del := strings.Index(write, "out.write("), strings.Index(write, "deleteDocument"); out < 0 || del < out {
		t.Error("deleteDocument is not in writeDocument after out.write(")
	}
	if strings.Contains(write, "serveAsset") {
		t.Error("writeDocument fetches the bytes")
	}
	finish := methodBody(t, s, "finishSave")
	before := func(first, then string) {
		if a, b := strings.Index(finish, first), strings.Index(finish, then); a < 0 || b < a {
			t.Errorf("finishSave: %q does not come before %q", first, then)
		}
	}
	before("pendingSavePath = null", "new Thread")
	before("serveAsset", "writeDocument(")
}

func TestBackupStrings(t *testing.T) {
	t.Parallel()
	androidStrings(t, map[string]map[string]string{
		"values/strings.xml":    {"backup_saved": "Backup saved", "backup_failed": "Could not save the backup"},
		"values-uk/strings.xml": {"backup_saved": "Резервну копію збережено", "backup_failed": "Не вдалося зберегти резервну копію"},
	})
}

// androidStrings checks the texts of the named strings, by resource file.
func androidStrings(t *testing.T, files map[string]map[string]string) {
	t.Helper()
	for file, want := range files {
		got := map[string]string{}
		for _, s := range parseXML(t, res+file).all("string") {
			got[s.attr("", "name")] = s.Text
		}
		for name, text := range want {
			if got[name] != text {
				t.Errorf("%s: %s = %q, want %q", file, name, got[name], text)
			}
		}
	}
}

// The launcher icon is adaptive and vector only.
func TestLauncherIcon(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"ic_launcher.xml", "ic_launcher_round.xml"} {
		text := read(t, res+"mipmap-anydpi-v26/"+name)
		contains(t, name, text, "<adaptive-icon", "@drawable/ic_launcher_foreground", "<background")
	}
	fg := strings.ToUpper(read(t, res+"drawable/ic_launcher_foreground.xml"))
	contains(t, "ic_launcher_foreground.xml", fg, "<VECTOR", "#CBA6F7")
	walk(t, res, func(p string) {
		if strings.Contains(p, "mipmap") && strings.HasSuffix(p, ".png") {
			t.Errorf("PNG icon left: %s", p)
		}
	})
}

func TestScaffoldLayout(t *testing.T) {
	t.Parallel()
	walk(t, "build", func(p string) {
		if strings.HasSuffix(p, ".go") {
			t.Errorf("Go file under build/: %s", p)
		}
		if filepath.Base(p) == "Taskfile.yml" {
			t.Errorf("Taskfile copied: %s", p)
		}
	})
	for _, f := range []string{"MainActivity.java", "WailsBridge.java", "WailsJSBridge.java", "WailsForegroundService.java"} {
		contains(t, f, read(t, javaDir+f), "package com.wails.app;")
	}
	if _, err := os.Stat(filepath.Join(root, "build/android/gradlew")); err != nil {
		t.Error(err)
	}
}

// Android Back. The page says in advance whether something is open;
// only then is Back intercepted and the page asked to close it.
func TestBack(t *testing.T) {
	t.Parallel()
	s := code(read(t, javaDir+"MainActivity.java"))
	for _, bad := range []string{`\bonBackPressed\s*\(`, `\bcanGoBack\b`, `\bgoBack\b`, `KEYCODE_ESCAPE`, `KEYCODE_BACK`,
		`dispatchKeyEvent`} {
		if regexp.MustCompile(bad).MatchString(s) {
			t.Errorf("MainActivity.java still has %s", bad)
		}
	}
	// without white space, so that line breaks do not matter
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	contains(t, "MainActivity.java", compact(s),
		"newOnBackPressedCallback(false)", "getOnBackPressedDispatcher().addCallback(this,")
	matches(t, "MainActivity.java", s,
		`@JavascriptInterface\s+public\s+void\s+setBack\s*\(`,
		`"[^"\n]*window\.sshdeckBack[^"\n]*"`,
		`BACK_ANSWER_MS\s*=\s*1000\b`,
		`webView\.postDelayed\s*\(`,
	)
	if strings.Count(s, "BACK_ANSWER_MS") < 2 {
		t.Error("BACK_ANSWER_MS is not used")
	}
	contains(t, "setBack", methodBody(t, s, "setBack"), "runOnUiThread", "setEnabled(")
	contains(t, "handleOnBackPressed", methodBody(t, s, "handleOnBackPressed"), "askPageToClose(")
	contains(t, "askPageToClose", methodBody(t, s, "askPageToClose"), "evaluateJavascript(", "leaveApp(")
	contains(t, "onPageStarted", methodBody(t, s, "onPageStarted"), "setEnabled(false)")
	leave := methodBody(t, s, "leaveApp")
	off, away := strings.Index(leave, "setEnabled(false)"), strings.Index(leave, "moveTaskToBack(true)")
	if off < 0 || away < off {
		t.Errorf("leaveApp does not disable the callback before it leaves: %s", leave)
	}
}

// Android 15 then takes the same path for Back as Android 16.
func TestManifestBackCallback(t *testing.T) {
	t.Parallel()
	if got := manifest(t).all("application")[0].attr(android, "enableOnBackInvokedCallback"); got != "true" {
		t.Errorf("enableOnBackInvokedCallback = %q, want true", got)
	}
}

// inOrder fails unless every part occurs and their first occurrences are in the
// given order.
func inOrder(t *testing.T, where, text string, parts ...string) {
	t.Helper()
	last := -1
	for _, p := range parts {
		i := strings.Index(text, p)
		if i <= last {
			t.Errorf("%s: want %q in this order", where, parts)
			return
		}
		last = i
	}
}

// The loss of the page's process must not end the app or the SSH
// sessions; the page opens anew. Text pins only: no test runs the Java.
func TestPageProcessLoss(t *testing.T) {
	t.Parallel()
	s := code(read(t, javaDir+"MainActivity.java"))
	// the body of a method, reported by the subtest that asks for it
	body := func(t *testing.T, name string) string { t.Helper(); return methodBody(t, s, name) }

	// a WebView client without this method lets Android end the whole app
	t.Run("S1 handler", func(t *testing.T) {
		matches(t, "MainActivity.java", s,
			`public\s+boolean\s+onRenderProcessGone\s*\(\s*WebView\s+view\s*,\s*RenderProcessGoneDetail\s+detail\s*\)`)
		contains(t, "MainActivity.java", s, "import android.webkit.RenderProcessGoneDetail;")
	})

	// the app survives, and the dead view is dropped before anything else
	t.Run("S2 the app goes on", func(t *testing.T) {
		gone := body(t, "boolean onRenderProcessGone")
		contains(t, "onRenderProcessGone", gone, "return true", "didCrash()", "dropPage(", "mayRestartPage(",
			"reopenPage(", "Lifecycle.State.STARTED", "R.string.page_lost", "moveTaskToBack(true)")
		matches(t, "onRenderProcessGone", gone, `view\s*[!=]=\s*webView`)
		for _, bad := range []string{"return false", "finish(", "System.exit", "killProcess"} {
			if strings.Contains(gone, bad) {
				t.Errorf("onRenderProcessGone has %q", bad)
			}
		}
		inOrder(t, "onRenderProcessGone", gone, "dropPage(", "Lifecycle.State.STARTED")
		inOrder(t, "onRenderProcessGone", gone, "dropPage(", "reopenPage(")
		// recreate() loses the id of a file pick in flight
		for _, bad := range []string{"recreate(", "setRendererPriorityPolicy"} {
			if strings.Contains(s, bad) {
				t.Errorf("MainActivity.java has %q", bad)
			}
		}
	})

	// no reference to the dead view and no pending Back outlives it
	t.Run("S3 dropPage", func(t *testing.T) {
		drop := body(t, "void dropPage")
		contains(t, "dropPage", drop, "webView = null", "bridge.setWebView(null)",
			"backCallback.setEnabled(false)", "backAwaited = 0", "removeView(", ".destroy()")
		inOrder(t, "dropPage", drop, "removeView(", ".destroy()")
	})

	t.Run("S4 reopenPage", func(t *testing.T) {
		inOrder(t, "reopenPage", body(t, "void reopenPage"),
			"setContentView(R.layout.activity_main)", "setupWebView()", "loadApplication()")
	})

	// a page that dies again and again is not reopened for ever
	t.Run("S5 limit", func(t *testing.T) {
		matches(t, "MainActivity.java", s,
			`PAGE_RESTARTS_MAX\s*=\s*3\b`, `PAGE_RESTARTS_WINDOW_MS\s*=\s*60_?000\b`)
		contains(t, "mayRestartPage", body(t, "boolean mayRestartPage"),
			"SystemClock.elapsedRealtime()", "PAGE_RESTARTS_WINDOW_MS", "PAGE_RESTARTS_MAX")
	})

	// a page lost in the background opens on return, outside the limit; no
	// third caller can get round the limit
	t.Run("S6 onStart", func(t *testing.T) {
		start := body(t, "void onStart")
		matches(t, "onStart", start, `webView\s*==\s*null`)
		contains(t, "onStart", start, "reopenPage(")
		if strings.Contains(start, "mayRestartPage(") {
			t.Error("onStart counts a reopening against the limit")
		}
		if n := strings.Count(s, "reopenPage("); n != 3 {
			t.Errorf("reopenPage( occurs %d times, want the definition and two calls", n)
		}
	})

	// the state without a view must not crash what runs in it
	t.Run("S7 no view", func(t *testing.T) {
		matches(t, "askPageToClose", body(t, "askPageToClose"), `webView\s*==\s*null`)
		matches(t, "executeJavaScript", body(t, "void executeJavaScript"), `webView\s*!=\s*null`)
		matches(t, "onDestroy", body(t, "void onDestroy"), `webView\s*!=\s*null`)
		bridge := code(read(t, javaDir+"WailsBridge.java"))
		contains(t, "WailsBridge.executeJavaScript", methodBody(t, bridge, "void executeJavaScript"), "view == null")
		methodBody(t, bridge, "void setWebView")
	})
}

func TestPageLostStrings(t *testing.T) {
	t.Parallel()
	androidStrings(t, map[string]map[string]string{
		"values/strings.xml":    {"page_lost": "The page keeps failing. Sessions keep running: open sshdeck again."},
		"values-uk/strings.xml": {"page_lost": "Сторінка дає збій. Сесії працюють далі: відкрийте sshdeck ще раз."},
	})
}
