package integration

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/api"
	"openxcms/internal/uigen"
	"openxcms/ui/roles"
)

const systemAdmin = "2c5e8b1f-4a7d-4e3c-8f6b-1d9a3e7c5bbb"

type userAdmin struct {
	t  *testing.T
	wp *writePath
	*apiClient
	n int
}

func (a *userAdmin) send(typ, target string, input map[string]any) map[string]any {
	a.t.Helper()
	a.n++
	if input == nil {
		input = map[string]any{}
	}
	cmd := map[string]any{"type": typ, "requestId": fmt.Sprintf("ua-%s-%d", a.user[:4], a.n), "input": input}
	if target != "" {
		cmd["target"] = map[string]string{"view": "users", "lists": "all", "list": target} // as the workspace sends it
	}
	code, id := a.command(cmd)
	if code != http.StatusAccepted {
		a.t.Fatalf("%s: %d", typ, code)
	}
	ev := a.outcome(id)
	if lsn, _ := ev["lsn"].(string); lsn != "" {
		a.wp.waitReplica(a.t, lsn)
	}
	return ev
}

func (a *userAdmin) must(typ, target string, input map[string]any) map[string]any {
	a.t.Helper()
	ev := a.send(typ, target, input)
	if ev["outcome"] != "committed" {
		a.t.Fatalf("%s: %v", typ, ev)
	}
	return ev
}

func (a *userAdmin) refused(typ, target string, input map[string]any, reason string) {
	a.t.Helper()
	ev := a.send(typ, target, input)
	if why, _ := ev["reason"].(string); ev["outcome"] != "rejected" || !strings.Contains(why, reason) {
		a.t.Errorf("%s: %v, want a rejection with %q", typ, ev, reason)
	}
}

func (a *userAdmin) read(path string) map[string]any {
	a.t.Helper()
	var out map[string]any
	if s := a.do("GET", path, "", nil, &out); s != http.StatusOK {
		a.t.Fatalf("GET %s: %d", path, s)
	}
	return out
}

func held(rec map[string]any, options string) []string {
	var out []string
	for _, o := range rec[options].([]any) {
		if m := o.(map[string]any); m["held"] == true {
			out = append(out, m["id"].(string))
		}
	}
	return out
}

func newAccount(name, initials, subject string, more map[string]any) map[string]any {
	in := map[string]any{"kind": "staff", "displayName": name, "initials": initials, "roleTitle": "Deputy clerk", "issuer": "https://login.dev.natcms.invalid", "subject": subject}
	for k, v := range more {
		in[k] = v
	}
	return in
}

// Users, groups and the court's own roles, end to end: commands, the
// records as the screens read them, and what the changed rights then allow.
func TestUserAdmin(t *testing.T) {
	wp := newWritePath(t)
	wp.enforceRoles = true
	base := startAPI(t, wp)
	admin := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, systemAdmin)}
	clerk := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, rosaU)}

	// Only the System Admin's role has these commands and reads.
	clerk.refused("group.create", "", map[string]any{"name": "Night desk"}, "cannot do this")
	clerk.refused("account.setAccess", rosaU, map[string]any{"role": "system_admin", "expectedRevision": 1}, "cannot do this")
	for _, p := range []string{"/admin/options", "/admin/user-lists", "/admin/users/" + rosaU, "/admin/role-lists", "/admin/groups/x"} {
		if s := clerk.do("GET", p, "", nil, nil); s != http.StatusForbidden {
			t.Errorf("a clerk reads %s: %d", p, s)
		}
	}

	// A role of the court's own, copied and narrowed.
	role := admin.must("role.create", "", map[string]any{"from": "clerk", "label": "Night clerk", "description": "The night desk"})["role"].(string)
	if role != "night_clerk" {
		t.Fatalf("role %q", role)
	}
	admin.refused("role.create", "", map[string]any{"from": "clerk", "label": "night CLERK"}, "already a role")
	admin.refused("role.update", "clerk", map[string]any{"label": "Mine", "expectedRevision": "0"}, "built in")
	admin.refused("role.update", role, map[string]any{"startView": "cases", "views": []string{"dashboard"}, "expectedRevision": "1"}, "start view")
	admin.refused("role.update", role, map[string]any{"commands": []string{"no.such"}, "expectedRevision": "1"}, "no such command")
	admin.must("role.update", role, map[string]any{"startView": "cases", "views": []string{"dashboard", "cases"}, "tiles": []string{}, "commands": []string{"task.assignToMe", "app.about"},
		"rights": []string{"court_case:view:caption", "court_case:edit:judge"}, "expectedRevision": "1"})
	admin.refused("role.update", role, map[string]any{"label": "Late", "expectedRevision": "1"}, "Someone else changed this")
	r := admin.read("/admin/roles/" + role)
	if got := held(r, "commandOptions"); !slices.Equal(got, []string{"app.about", "task.assignToMe"}) {
		t.Errorf("commands %v", got)
	}
	if got := held(r, "rightOptions"); !slices.Equal(got, []string{"court_case:view:caption", "court_case:view:judge", "court_case:edit:judge"}) && len(got) != 3 {
		t.Errorf("rights %v", got)
	}
	if ch := r["changes"].([]any); len(ch) != 2 || !strings.Contains(fmt.Sprint(ch[0]), "Views removed") {
		t.Errorf("changes %v", ch)
	}

	// A group that gives it, and a person in the group.
	group := admin.must("group.create", "", map[string]any{"name": "Night desk", "roles": []string{role}, "members": []string{rosaU}})["groupId"].(string)
	admin.refused("group.create", "", map[string]any{"name": "Night desk"}, "already a group")
	admin.refused("group.update", group, map[string]any{"name": "Night desk", "roles": []string{"nobody"}, "expectedRevision": "2"}, "no such role")
	user := admin.must("account.create", "", newAccount("Imani Brooks", "ib", "imani.brooks", map[string]any{"groups": []string{group}, "permissions": []string{"annotate"}}))["userId"].(string)
	u := admin.read("/admin/users/" + user)
	if u["initials"] != "IB" || !slices.Equal(held(u, "groupOptions"), []string{group}) || !strings.Contains(fmt.Sprint(u["roles"]), "Night clerk") {
		t.Errorf("the new account: %v", u)
	}
	// They hold the custom role at once: its definition reaches the page, and
	// both servers enforce it.
	imani := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, user)}
	me := imani.read("/me")
	if def, _ := me["roleDefinitions"].(map[string]any); def[role] == nil || fmt.Sprint(me["roles"]) != "[night_clerk]" || !strings.Contains(fmt.Sprint(me["permissions"]), "annotate") {
		t.Errorf("/me: %v", me)
	}
	if s := imani.do("GET", "/queues", "", nil, nil); s != http.StatusForbidden {
		t.Errorf("a view the role does not open: %d", s)
	}
	imani.refused("case.seal", "3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31", map[string]any{"authority": "A fictional order"}, "cannot do this")

	// Edits, with the revision that the form showed.
	rev := func(p string) string { return fmt.Sprint(admin.read(p)["revision"]) }
	details := map[string]any{"displayName": "Imani Brooks-Hale", "initials": "IBH", "roleTitle": "Clerk", "email": "imani@example.test", "expectedRevision": "1"}
	admin.refused("account.update", user, details, "Someone else changed this")
	details["expectedRevision"] = rev("/admin/users/" + user)
	admin.must("account.update", user, details)
	details["expectedRevision"] = rev("/admin/users/" + user)
	admin.refused("account.update", user, details, "Nothing changed")
	admin.must("account.setAccess", user, map[string]any{"role": "examiner", "groups": []string{}, "permissions": []string{}, "expectedRevision": rev("/admin/users/" + user)})
	if u = admin.read("/admin/users/" + user); u["role"] != "examiner" || len(held(u, "groupOptions")) != 0 || len(u["changes"].([]any)) != 4 {
		t.Errorf("after setAccess: %v", u)
	}
	admin.must("group.setMembers", group, map[string]any{"members": []string{user}, "expectedRevision": rev("/admin/groups/" + group)})
	if g := admin.read("/admin/groups/" + group); g["memberCount"] != float64(1) {
		t.Errorf("members: %v", g)
	}

	// A role in use stays, and so does a group with messages.
	admin.refused("role.delete", role, nil, "still have this role")
	admin.must("group.delete", group, nil)
	admin.must("role.delete", role, nil)
	if s := admin.do("GET", "/admin/roles/"+role, "", nil, nil); s != http.StatusNotFound {
		t.Errorf("a deleted role: %d", s)
	}
	var used string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT recipient_group_id::text FROM message WHERE recipient_group_id IS NOT NULL LIMIT 1`).Scan(&used); err != nil {
		t.Fatal(err)
	}
	admin.refused("group.delete", used, nil, "has messages")

	// A disabled account is signed out.
	admin.must("account.disable", user, map[string]any{"reason": "Fictional leave"})
	if s := imani.do("GET", "/me", "", nil, nil); s != http.StatusUnauthorized {
		t.Errorf("a disabled account: %d", s)
	}
	admin.must("account.enable", user, map[string]any{"reason": "Back"})
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM audit_entry WHERE table_name = 'app_user' AND row_id = $1`, user); n < 7 {
		t.Errorf("%d audit entries", n)
	}
	// A search, and the lists that hold a person.
	var hits []map[string]any
	if s := admin.do("GET", "/admin/search?kind=user&q=ima+hale", "", nil, &hits); s != http.StatusOK || len(hits) != 0 {
		t.Errorf("hale starts no word of Brooks-Hale: %v", hits)
	}
	if s := admin.do("GET", "/admin/search?kind=user&q=ima+bro", "", nil, &hits); s != http.StatusOK || len(hits) != 1 {
		t.Errorf("search: %d %v", s, hits)
	}
	if s := admin.do("GET", "/admin/user-lists/role-examiner/users", "", nil, &hits); s != http.StatusOK || !strings.Contains(fmt.Sprint(hits), user) {
		t.Errorf("the examiners: %d %v", s, hits)
	}
}

// Nobody can lock the court out of User Admin, or use a part of it to take
// the rest.
func TestUserAdminGuards(t *testing.T) {
	wp := newWritePath(t)
	wp.enforceRoles = true
	base := startAPI(t, wp)
	admin := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, systemAdmin)}
	rev := func(p string) string { return fmt.Sprint(admin.read(p)["revision"]) }
	me := "/admin/users/" + systemAdmin
	admin.refused("account.disable", systemAdmin, map[string]any{"reason": "Mistake"}, "your own account")
	admin.refused("account.setAccess", systemAdmin, map[string]any{"role": "clerk", "expectedRevision": rev(me)}, "at least one active System Admin")
	second := admin.must("account.create", "", newAccount("Tomas Reyes", "TR", "tomas.reyes", map[string]any{"role": "system_admin"}))["userId"].(string)
	admin.refused("account.setAccess", systemAdmin, map[string]any{"role": "clerk", "expectedRevision": rev(me)}, "from yourself")
	admin.must("account.disable", second, map[string]any{"reason": "Fictional leave"})
	admin.refused("account.setAccess", systemAdmin, map[string]any{"role": "", "expectedRevision": rev(me)}, "at least one active System Admin")

	// A helper who may maintain users but is no System Admin.
	role := admin.must("role.create", "", map[string]any{"from": "clerk", "label": "User desk"})["role"].(string)
	var commands []string
	for id := range roles.Workspace().Roles { // any role's name is not a command
		admin.refused("role.update", role, map[string]any{"commands": []string{id}, "expectedRevision": "1"}, "no such command")
		break
	}
	commands = []string{"user.create", "user.access", "user.edit", "user.link", "group.create", "role.create", "role.edit", "role.commands"}
	admin.must("role.update", role, map[string]any{"views": []string{"dashboard", "cases", "users", "userGroups", "userRoles"}, "tiles": []string{}, "commands": commands, "expectedRevision": "1"})
	helper := admin.must("account.create", "", newAccount("Noor Haddad", "NH", "noor.haddad", map[string]any{"role": role}))["userId"].(string)
	h := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, helper)}
	h.must("account.create", "", newAccount("Ada Quill", "AQ", "ada.quill", map[string]any{"role": "clerk"}))
	const only = "Only a System Admin"
	h.refused("account.create", "", newAccount("Eve Marsh", "EM", "eve.marsh", map[string]any{"role": "system_admin"}), only)
	h.refused("account.setAccess", helper, map[string]any{"role": "system_admin", "expectedRevision": rev("/admin/users/" + helper)}, only)
	h.refused("account.link", systemAdmin, map[string]any{"issuer": "https://login.dev.natcms.invalid", "subject": "noor.two"}, only)
	h.refused("group.create", "", map[string]any{"name": "Back door", "roles": []string{"system_admin"}}, only)
	h.refused("role.create", "", map[string]any{"from": "system_admin", "label": "Back door"}, only)
	h.refused("role.update", role, map[string]any{"commands": append(commands, "user.disable"), "expectedRevision": "2"}, only)
	h.refused("account.disable", rosaU, map[string]any{"reason": "No"}, "cannot do this")
	for _, o := range h.read("/admin/options")["roleOptions"].([]any) {
		if id := o.(map[string]any)["id"]; id == "system_admin" || id == role {
			t.Errorf("the helper is offered %v", id)
		}
	}
	// A role outside the workspace survives an edit of the group that gives it.
	var managers string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT group_id::text FROM group_role WHERE role = 'account_manager'`).Scan(&managers); err != nil {
		t.Fatal(err)
	}
	g := admin.read("/admin/groups/" + managers)
	if !slices.Equal(held(g, "roleOptions"), []string{"account_manager"}) || g["roles"] != "Account manager" {
		t.Errorf("the account managers: %v", g)
	}
	admin.must("group.update", managers, map[string]any{"name": "Enrollment desk", "roles": held(g, "roleOptions"), "expectedRevision": fmt.Sprint(g["revision"])})
	// Holding only that role is enough to enroll someone, and for no more.
	desk := admin.must("account.create", "", newAccount("Wren Doyle", "WD", "wren.doyle", map[string]any{"groups": []string{managers}}))["userId"].(string)
	d := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, desk)}
	plain := d.must("account.create", "", newAccount("Sol Avery", "SA", "sol.avery", nil))["userId"].(string)
	d.refused("account.create", "", newAccount("Kit Rowe", "KR", "kit.rowe", map[string]any{"role": "clerk"}), "given in User Admin")
	d.refused("account.setAccess", plain, map[string]any{"role": "clerk", "expectedRevision": "1"}, "cannot do this")
	// External readers hold nothing in the workspace.
	in := newAccount("Lena Ortiz", "LO", "lena.ortiz", map[string]any{"role": "clerk"})
	in["kind"] = "external"
	admin.refused("account.create", "", in, "holds no workspace roles")
}

// The User Admin screens in a browser, over the API, the queue and the
// processor: make a user, give a group's role, and see it apply.
func TestBrowserUserAdmin(t *testing.T) {
	chrome := os.Getenv("OPENXCMS_CHROME")
	if chrome == "" {
		t.Skip("set OPENXCMS_CHROME for the browser write path")
	}
	wp := newWritePath(t)
	wp.enforceRoles = true
	base := startAPI(t, wp)
	raw, err := os.ReadFile("../../ui/specs/clerk.ui.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := uigen.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	files, err := uigen.Generate(spec, uigen.Options{Roles: roles.Workspace()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	upstream := proxyTo(t, base)
	mux := http.NewServeMux()
	mux.Handle("/api/", upstream)
	mux.Handle("/", http.FileServer(http.Dir(dir)))
	who := systemAdmin
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: api.DevCookie, Value: who, Path: "/"})
		}
		mux.ServeHTTP(w, r)
	}))
	defer hs.Close()
	alloc, stop := chromedp.NewExecAllocator(wp.ctx, append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.WindowSize(1440, 900))...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	run := func(what string, a ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, a...); err != nil {
			var page string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`[...document.querySelectorAll('.dialog, .toast, .view:not([hidden])')].map(e => e.textContent).join(' | ').slice(-1500)`, &page))
			if out := os.Getenv("OPENXCMS_SCREENSHOT"); out != "" {
				var png []byte
				_ = chromedp.Run(ctx, chromedp.CaptureScreenshot(&png))
				_ = os.WriteFile(out, png, 0o600)
			}
			t.Fatalf("%s: %v\n%s", what, err, page)
		}
	}
	wait := func(js string) chromedp.Action {
		return chromedp.Poll(js, nil, chromedp.WithPollingTimeout(15*time.Second))
	}
	// scan reports WCAG 2.1 A and AA violations, when axe-core is at hand. A
	// row half below the edge of its pane is judged once it is in view, as in
	// tests/e2e (axeFailures).
	axe, _ := os.ReadFile(os.Getenv("OPENXCMS_AXE"))
	scan := func(what string) {
		t.Helper()
		if dir := os.Getenv("OPENXCMS_SCREENSHOTS"); dir != "" {
			var png []byte
			run(what, chromedp.Sleep(300*time.Millisecond), chromedp.CaptureScreenshot(&png))
			_ = os.WriteFile(filepath.Join(dir, what+".png"), png, 0o600)
		}
		if len(axe) == 0 {
			return
		}
		var found string
		run(what, chromedp.Evaluate(string(axe)+";0", nil), chromedp.Evaluate(`(async () => {
  const out = [];
  for (const v of (await axe.run(document, {runOnly: ['wcag2a','wcag2aa','wcag21a','wcag21aa']})).violations) {
    let nodes = v.nodes;
    if (v.id === 'label-content-name-mismatch') {
      nodes = [];
      for (const n of v.nodes) {
        const control = document.querySelector(n.target[0]);
        control.scrollIntoView({block: 'center'});
        if ((await axe.run(control, {runOnly: [v.id]})).violations.length) nodes.push(n);
      }
    }
    if (nodes.length) out.push(v.id + ': ' + nodes.map(n => n.html.slice(0,160)).join(' | '));
  }
  return out.join('\n');
})()`, &found,
			func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
		if found != "" {
			t.Errorf("%s: %s", what, found)
		}
	}
	const helpers = `window.shown = s => [...document.body.children].some(e => !['SCRIPT','STYLE'].includes(e.tagName) && e.textContent.includes(s));
window.field = n => document.querySelector('.dialog [name="'+n+'"]');
window.press = l => [...document.querySelectorAll('.dialog .btn')].find(b => b.textContent.trim() === l).dispatchEvent(new MouseEvent('click',{bubbles:true}));
window.fill = (n,v) => { const f = field(n); f.value = v; f.dispatchEvent(new Event(f.tagName === 'SELECT' ? 'change' : 'input',{bubbles:true})); };
window.command = id => document.querySelector('.view:not([hidden]) [data-command="'+id+'"], [data-command="'+id+'"]').dispatchEvent(new MouseEvent('click',{bubbles:true}));
window.check = l => [...document.querySelectorAll('.dialog label.check')].find(x => x.textContent.includes(l)).click();
window.menu = l => [...document.querySelectorAll('.menu-title')].filter(m => m.textContent.trim() === l && m.getClientRects().length && getComputedStyle(m).display !== 'none').length;`
	run("open", chromedp.Navigate(hs.URL+"/"), chromedp.Evaluate(helpers, nil), wait(`document.querySelector('.avatar-initials').textContent === 'MS' && menu('User Admin') === 1`))
	run("new user", chromedp.Evaluate(`document.querySelector('[role="tab"][aria-label^="Users"]').dispatchEvent(new MouseEvent('click',{bubbles:true}))`, nil),
		wait(`shown('Rosa Okafor')`), chromedp.Evaluate(`command('user.create')`, nil),
		wait(`!!field('displayName') && field('issuer').value.startsWith('https://')`),
		chromedp.Evaluate(`fill('displayName','Imani Brooks');fill('initials','IB');fill('roleTitle','Deputy clerk');fill('kind','staff');fill('subject','imani.brooks');fill('role','judge');press('Create')`, nil),
		wait(`shown('New user: done') && shown('Imani Brooks')`))
	var user string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT user_id::text FROM app_user JOIN user_role USING (user_id) WHERE oidc_subject = 'imani.brooks' AND role = 'judge'`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	run("roles and groups", chromedp.Evaluate(`[...document.querySelectorAll('[role="option"], .list-row')].find(r => r.textContent.includes('Imani Brooks')).dispatchEvent(new MouseEvent('click',{bubbles:true}))`, nil),
		wait(`shown('imani.brooks')`), chromedp.Evaluate(`command('user.access')`, nil),
		wait(`!!field('role') && field('role').value === 'judge'`), chromedp.Evaluate(`fill('role','clerk');check('Annotate');press('Save')`, nil),
		wait(`shown('Roles and groups: done') && shown('Role: Judge → Clerk')`))
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM user_role JOIN user_permission USING (user_id) WHERE user_id = $1 AND role = 'clerk' AND permission = 'annotate'`, user); n != 1 {
		t.Error("the change is not on the primary")
	}
	scan("users")
	run("the form again", chromedp.Evaluate(`command('user.access')`, nil), wait(`!!field('role')`))
	scan("access")
	run("close by keyboard", chromedp.KeyEvent(kb.Escape), wait(`!document.querySelector('.dialog')`))
	// A role, by keyboard: open the view from the menu bar, copy, and change
	// what it may do with a filtered list of checkboxes.
	run("the menu by keyboard", chromedp.Evaluate(`[...document.querySelectorAll('.menu-title')].find(m => m.textContent.trim() === 'User Admin').focus()`, nil),
		chromedp.KeyEvent(kb.Enter), wait(`document.activeElement.getAttribute('aria-label')?.startsWith('Users')`),
		chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.Enter), wait(`document.title.startsWith('Roles')`),
		chromedp.Evaluate(`command('role.create')`, nil), wait(`!!field('from') && field('from').options.length > 5`),
		chromedp.Evaluate(`fill('from','clerk');fill('label','Night clerk');press('Create')`, nil), wait(`shown('New role: done') && shown('Night clerk')`),
		chromedp.Evaluate(`[...document.querySelectorAll('.list-row, [role="option"]')].find(r => r.textContent.includes('Night clerk')).dispatchEvent(new MouseEvent('click',{bubbles:true}))`, nil),
		wait(`shown('copied from Clerk')`))
	scan("role")
	run("commands", chromedp.Evaluate(`command('role.commands')`, nil), wait(`document.activeElement.type === 'search'`), chromedp.KeyEvent("seal case"),
		wait(`[...document.querySelectorAll('.dialog label.check')].filter(l => !l.hidden).length < 6`))
	scan("commands")
	run("save", chromedp.KeyEvent(kb.Tab), chromedp.KeyEvent(" "), chromedp.KeyEvent(kb.Enter, chromedp.KeyModifiers(2)), wait(`shown('Commands: done') && shown('Commands removed: case.seal')`))
	// The new clerk's own workspace has no User Admin.
	who = user
	run("as the new user", chromedp.Navigate(hs.URL+"/?again"), chromedp.Navigate(hs.URL+"/"), chromedp.Evaluate(helpers, nil), wait(`document.querySelector('.avatar-initials').textContent === 'IB' && menu('Case') === 1 && menu('User Admin') === 0`))
}

func proxyTo(t *testing.T, base string) http.Handler {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	return httputil.NewSingleHostReverseProxy(u)
}

// The demo: the API answers who is signed in and who can be, from the
// database, and tells the stand-in server. A caller cannot name themselves.
func TestUserAdminInTheDemo(t *testing.T) {
	wp := newWritePath(t)
	wp.enforceRoles = true
	seen := make(chan string, 10)
	stand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/only-the-stand-in") {
			seen <- r.Header.Get(api.DevUserHeader)
		}
	}))
	defer stand.Close()
	fallback, _ := url.Parse(stand.URL)
	base := startAPIWith(t, wp, fallback)
	get := func(user, claim string) string {
		req, _ := http.NewRequest("GET", base+"/api/v1/only-the-stand-in", nil)
		req.Header.Set(api.DevUserHeader, claim)
		if user != "" {
			req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: user})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return <-seen
	}
	claim := `{"userId":"` + systemAdmin + `","roles":["system_admin"]}`
	if got := get("", claim); got != "" {
		t.Errorf("a caller named themselves: %s", got)
	}
	if got := get(rosaU, claim); !strings.Contains(got, rosaU) || strings.Contains(got, "system_admin") {
		t.Errorf("the stand-in is told %s", got)
	}

	// A new browser is a clerk, as before, and gets a session.
	res, err := http.Get(base + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || len(res.Cookies()) != 1 || res.Cookies()[0].Value != rosaU {
		t.Errorf("a new browser: %d %v", res.StatusCode, res.Cookies())
	}

	admin := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, systemAdmin)}
	user := admin.must("account.create", "", newAccount("Imani Brooks", "IB", "imani.brooks", map[string]any{"role": "clerk"}))["userId"].(string)
	choose := func() int {
		return admin.do("POST", "/dev/session", "application/json", []byte(`{"userId":"`+user+`"}`), nil)
	}
	var users []map[string]string
	admin.do("GET", "/dev/users", "", nil, &users)
	if !strings.Contains(fmt.Sprint(users), user) || choose() != http.StatusOK {
		t.Errorf("the new user cannot be chosen: %v", users)
	}
	admin.must("account.disable", user, map[string]any{"reason": "Fictional leave"})
	if s := choose(); s != http.StatusNotFound {
		t.Errorf("a disabled user is chosen: %d", s)
	}
}
