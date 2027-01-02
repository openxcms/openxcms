package e2e

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/store"
)

// These port the FiveQL regression suites to the query workspace. Each runs
// the shipped files in a browser. docs/query-workspace.md maps them.

// workspace opens the definition of an unpublished integration.
func workspace(t *testing.T, seed string) (string, *store.Config, context.Context) {
	t.Helper()
	base, db, ctx := dataSite(t)
	if seed != "" {
		if _, err := db.Pool.Exec(t.Context(), seed); err != nil {
			t.Fatal(err)
		}
	}
	open(t, ctx, base+"/data/#outgoing/efiling/definition")
	return base, db, ctx
}

func open(t *testing.T, ctx context.Context, address string) {
	t.Helper()
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(address), chromedp.WaitVisible("#tvw", chromedp.ByQuery), helpers)
}

var helpers = chromedp.Evaluate(`(() => {
  window.confirm = () => true;
  window.sql = () => document.querySelector("#sqlstmt").value.replace(/\s+/g," ").replace(/;$/,"");
  window.typeSQL = text => { const s = document.querySelector("#sqlstmt"); s.value = text; s.dispatchEvent(new Event("input")); };
  window.ticked = () => shown("#tvw input").filter(n => n.checked).map(n => n.getAttribute("aria-label")).join();
  window.box = name => shown('#tvw input[aria-label="'+name+'"]')[0];
  window.cells = () => [...document.querySelectorAll("#where text:not(.short-label)")].map(n => n.textContent.trim()).filter(Boolean).join("|");
  window.result = () => [...document.querySelectorAll(".query-views tbody tr")].map(r => [...r.cells].map(c => c.textContent).join()).join("|");
  window.tabsOpen = () => [...document.querySelectorAll(".query-list [aria-pressed]")].map(b => (b.getAttribute("aria-pressed") === "true" ? "*" : "")+b.textContent).join("|");
  window.workspaceState = () => [sql(),ticked(),cells(),tabsOpen(),result(),draft(),document.querySelector(".query-views .error")?.textContent].join("\n  ");
  window.draft = () => document.querySelector("#draft-status").textContent;
})()`, nil)

func typeSQL(text string) chromedp.Action {
	return chromedp.Evaluate(`typeSQL(`+strconv.Quote(text)+`)`, nil)
}

func is(expression, want string) string { return expression + "===" + strconv.Quote(want) }

// edit opens a criteria cell from the keyboard.
func edit(id string) chromedp.Action {
	at := `#where [data-control="` + id + `"]`
	return chromedp.Tasks{chromedp.WaitReady(at, chromedp.ByQuery), chromedp.Focus(at, chromedp.ByQuery), chromedp.KeyEvent(kb.Enter)}
}

func enter(text string) chromedp.Action {
	return chromedp.Tasks{chromedp.WaitVisible("body > .criteria-combo input", chromedp.ByQuery), chromedp.KeyEvent(text), chromedp.KeyEvent(kb.Enter)}
}

func operator(op string) chromedp.Action {
	return chromedp.Tasks{chromedp.WaitVisible("body > select.criteria-operator", chromedp.ByQuery), chromedp.SetValue("body > select.criteria-operator", op, chromedp.ByQuery),
		chromedp.Evaluate(`document.querySelector("body > select.criteria-operator")?.dispatchEvent(new Event("change"))`, nil)}
}

// Typed SQL opens the tree at every column it returns, however it joins.
func TestSelectionFollowsTypedSQL(t *testing.T) {
	_, _, ctx := workspace(t, "")
	want := func(name, expression string) { t.Helper(); eventually(t, ctx, name, expression, 4*time.Second) }

	run(t, ctx, typeSQL("SELECT example_party.id, example_case.caption FROM example_party JOIN example_case ON example_party.case_id = example_case.id"))
	want("the joined column is shown and checked", is("ticked()", "example_party.id,example_case.caption")+` && document.querySelector("#extract-source").value==="example_party"`)
	run(t, ctx, typeSQL("SELECT example_party.case_id FROM example_party JOIN example_case ON example_party.case_id = example_case.id"))
	want("a changed list moves the checks", is("ticked()", "example_party.case_id"))
	run(t, ctx, typeSQL("SELECT caption FROM example_case"))
	want("a changed table moves the tree", is("ticked()", "example_case.caption")+` && document.querySelector("#tvw .active").textContent==="example_case"`)
	run(t, ctx, typeSQL("select ID, Case_Id from EXAMPLE_PARTY where ID = 'p1'"))
	want("names match in any letter case", is("ticked()", "example_party.id,example_party.case_id")+` && result()==="p1,c1"`)

	// Joins that no foreign key describes, and a joined subquery.
	run(t, ctx, typeSQL("SELECT p.id, x.caption, n.total FROM example_party p LEFT JOIN example_case x ON x.caption <> p.id LEFT JOIN (SELECT case_id, count(*) AS total FROM example_party GROUP BY case_id) n ON n.case_id = p.case_id AND x.id = n.case_id WHERE p.id = 'p1'"))
	want("other joins are listed by their alias", is("ticked()", "x.caption,n.total,example_party.id"))
	axeScan(t, ctx, "joins without a foreign key", "body")
	run(t, ctx, chromedp.Evaluate(`box("x.id").click()`, nil), chromedp.Evaluate(`box("n.total").click()`, nil))
	want("their boxes change the query", `sql().startsWith("SELECT p.id, x.caption, x.id AS ") && !/SELECT[^(]*n\.total/.test(sql()) && ticked()==="⋈ x,x.id,x.caption,example_party.id"`)

	// A person's own tick keeps the branches they closed closed.
	run(t, ctx, typeSQL("SELECT example_party.id, example_case.caption FROM example_party JOIN example_case ON example_party.case_id = example_case.id"))
	want("open again", `!!box("example_case.caption")`)
	run(t, ctx, clickShown(`.toggle-btn[aria-label="example_party.case_id → example_case"]`), chromedp.Evaluate(`box("example_party.case_id").click()`, nil))
	want("closed branch stays closed", `!box("example_case.caption") && sql().includes("example_party.case_id FROM")`)

	// SQL that cannot be read yet leaves the tree as it was, and says why.
	run(t, ctx, chromedp.Click("#tab-data", chromedp.ByQuery), typeSQL("SELECT nope FROM example_party"))
	want("SQLite's own message", `document.querySelector(".query-views .error").textContent.endsWith("no such column: nope")`)
}

// Unchecking a column also removes its sort, and the headings show the sort.
func TestSortingShowsAndFollows(t *testing.T) {
	_, _, ctx := workspace(t, "")
	want := func(name, expression string) { t.Helper(); eventually(t, ctx, name, expression, 4*time.Second) }
	head := `document.querySelector(".query-views th")`
	run(t, ctx, typeSQL("SELECT id, case_id FROM example_party"))
	want("rows", `document.querySelectorAll(".query-views th button").length===2`)
	for _, step := range []struct{ order, aria string }{{" ORDER BY id ASC", "ascending"}, {" ORDER BY id DESC", "descending"}, {"", ""}} {
		run(t, ctx, chromedp.Evaluate(head+`.querySelector("button").click()`, nil))
		want("sort"+step.order, is("sql()", "SELECT id, case_id FROM example_party"+step.order)+` && (`+head+`.getAttribute("aria-sort")||"")===`+strconv.Quote(step.aria))
	}
	run(t, ctx, typeSQL("SELECT id, case_id FROM example_party ORDER BY case_id DESC, id"), chromedp.Evaluate(`box("example_party.case_id").click()`, nil))
	want("the column takes its sort with it", is("sql()", "SELECT id FROM example_party ORDER BY id"))
}

// Every cell of a criteria row, with values that need care.
func TestCriteriaValuesAndOperators(t *testing.T) {
	_, _, ctx := workspace(t, "")
	q := chromedp.ByQuery
	from := "SELECT id FROM example_party"
	want := func(name, where string) {
		t.Helper()
		eventually(t, ctx, name, is("sql()", from+where), 4*time.Second)
	}
	// The list holds the column's own values, though the query returns none.
	run(t, ctx, typeSQL(from+" WHERE case_id = 'none'"), edit("c0r0"))
	eventually(t, ctx, "values of the column", is(`[...document.querySelectorAll(".criteria-combo-item")].map(n => n.textContent).join()`, "(None),c1,c2"), 4*time.Second)
	axeScan(t, ctx, "criteria values", "body")
	run(t, ctx, chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.Enter))
	want("a value from the list", " WHERE case_id = 'c1'")
	run(t, ctx, edit("c0r0"), chromedp.WaitVisible("body > .criteria-combo-list", q), chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.Enter))
	want("(None)", " WHERE case_id IS NULL")
	run(t, ctx, edit("c1r0"), operator("<>"))
	want("not (None)", " WHERE case_id IS NOT NULL")
	// Ctrl takes several values, which become a list when it is released.
	run(t, ctx, typeSQL(from+" WHERE case_id = 'none'"), edit("c0r0"))
	eventually(t, ctx, "values", `document.querySelectorAll(".criteria-combo-item").length===3`, 4*time.Second)
	run(t, ctx, chromedp.Evaluate(`(() => {
  const press = n => document.querySelectorAll(".criteria-combo-item")[n].dispatchEvent(new MouseEvent("mousedown",{bubbles:true,cancelable:true,ctrlKey:true}));
  press(1); press(2);
  document.dispatchEvent(new KeyboardEvent("keyup",{key:"Control",bubbles:true}));
})()`, nil))
	want("several values", " WHERE case_id IN ('c1', 'c2')")
	eventually(t, ctx, "they filter", is("result()", "p1|p2|p3"), 4*time.Second)
	run(t, ctx, edit("c1r0"), operator("="))
	want("back to one value", " WHERE case_id = 'c1'")

	for _, step := range []struct{ start, op, value, where string }{
		{" WHERE id = 'p1'", "IN", "p1, p2", " WHERE id IN ('p1', 'p2')"},
		{" WHERE id = 'p1'", "IN", "(SELECT id FROM example_case)", " WHERE id IN (SELECT id FROM example_case)"},
		{" WHERE id = 'p1'", "BETWEEN", "p1 AND p2", " WHERE id BETWEEN 'p1' AND 'p2'"},
		{" WHERE id = 'p1'", "IS", "not null", " WHERE id IS NOT NULL"},
		{" WHERE id = 'p1'", "LIKE", "%O'Brien%", " WHERE id LIKE '%O''Brien%'"},
		{" WHERE id = 'p1'", "=", "12", " WHERE id = '12'"},
		{" WHERE id = 'p1'", "=", "lower('P2')", " WHERE id = lower('P2')"},
		{" WHERE id = 'p1'", "=", "Smith (Estate)", " WHERE id = 'Smith (Estate)'"},
		{" WHERE length(id) = 1", "=", "2", " WHERE length(id) = 2"},
	} {
		run(t, ctx, typeSQL(from+step.start))
		if step.op != "=" {
			run(t, ctx, edit("c1r0"), operator(step.op))
		}
		run(t, ctx, edit("c0r0"), enter(step.value))
		want(step.op+" "+step.value, step.where)
		eventually(t, ctx, "it runs: "+step.where, `!document.querySelector(".query-views .error") && !!document.querySelector(".query-views table")`, 4*time.Second)
	}
	// Escape changes nothing, and closing the editor leaves nothing behind.
	run(t, ctx, typeSQL(from+" WHERE id = 'p1'"), edit("c0r0"), chromedp.WaitVisible("body > .criteria-combo input", q), chromedp.KeyEvent("zz"), chromedp.KeyEvent(kb.Escape))
	want("Escape", " WHERE id = 'p1'")
	eventually(t, ctx, "nothing left open", `!document.querySelector("body > .criteria-combo,body > .criteria-combo-list")`, time.Second)
	// Long conditions stay inside their cells, with the text in a tooltip.
	run(t, ctx, typeSQL(from+" WHERE id NOT IN (SELECT id FROM example_case WHERE caption LIKE 'Example%' AND caption <> 'Example Estate') AND EXISTS (SELECT 1 FROM example_case WHERE example_case.id = example_party.case_id AND example_case.caption LIKE 'Example%')"))
	eventually(t, ctx, "clipped", `(() => {
  const marks = [...document.querySelectorAll("#where .short-label")], area = document.querySelector("#where").getBoundingClientRect();
  return marks.length===2 && marks.every(n => n.textContent.endsWith("…") && n.getBoundingClientRect().left >= area.left && n.getBoundingClientRect().right <= area.right) && document.querySelectorAll("#where rect title").length===2 && cells().includes("NOT|id|IN|(SELECT id FROM");
})()`, 3*time.Second)
	run(t, ctx, edit("remove1"))
	want("the other stays whole", " WHERE NOT (id IN (SELECT id FROM example_case WHERE caption LIKE 'Example%' AND caption <> 'Example Estate'))")

	// A full outer join cannot be made to exist. A joined table can.
	fields := `[...document.querySelectorAll(".criteria-combo-item.is-table")].map(n => n.textContent).join()`
	join := "SELECT example_party.id FROM example_party %s JOIN example_case ON example_party.case_id = example_case.id WHERE example_party.id = 'p1'"
	for kind, offered := range map[string]string{"FULL OUTER": "", "LEFT OUTER": "example_case"} {
		run(t, ctx, typeSQL(strings.Replace(join, "%s", kind, 1)), edit("c2r0"), chromedp.WaitVisible("body > .criteria-combo input", q), chromedp.Evaluate(`document.querySelector("body > .criteria-combo input").value = ""`, nil), chromedp.KeyEvent(kb.ArrowDown))
		eventually(t, ctx, kind, is(fields, offered)+` && document.querySelectorAll(".criteria-combo-item").length>=4`, 2*time.Second)
		run(t, ctx, chromedp.KeyEvent(kb.Escape))
	}
}

// Every criteria tree of up to five conditions, with every connector, keeps
// its meaning and shape through the grid: 5,521 trees, all truth values.
func TestCriteriaTrees(t *testing.T) {
	_, _, ctx := workspace(t, "")
	run(t, ctx, chromedp.Evaluate(`void (async () => {
  const shapes = n => {
    if (n === 1) return [null];
    const out = [], parts = (left,list) => {
      if (!left) { if (list.length > 1) out.push(...list.reduce((all,p) => all.flatMap(c => shapes(p).map(s => [...c,s])),[[]])); return; }
      for (let i = 1; i <= left; i++) parts(left-i,[...list,i]);
    };
    parts(n,[]);
    return out;
  };
  const groups = s => s ? 1+s.reduce((n,c) => n+groups(c),0) : 0;
  const write = (shape,state) => {
    if (!shape) return "p"+state.row+++" = 1";
    const pick = state.code % 4; state.code = Math.floor(state.code/4);
    return (pick >= 2 ? "NOT " : "")+"("+shape.map(s => write(s,state)).join(pick % 2 ? " OR " : " AND ")+")";
  };
  // The page forbids eval, so conditions are worked out here.
  const js = text => {
    const words = text.match(/p\d|AND|OR|NOT|[()]/g);
    return bits => {
      let at = 0;
      const one = () => {
        const w = words[at++];
        if (w === "NOT") return !one();
        if (w === "(") { const v = any(); at++; return v; }
        return !!(bits & 1<<w[1]);
      };
      const all = () => { let v = one(); while (words[at] === "AND") { at++; v = one() && v; } return v; };
      const any = () => { let v = all(); while (words[at] === "OR") { at++; v = all() || v; } return v; };
      return any();
    };
  };
  const core = {items:[{expr:"p0",as:""}],joins:[],from:{alias:"t",table:"t"},where:"",group:"",having:"",order:""};
  const stop = new AbortController();
  const grid = queryGrid({key:() => "t",shownAll:() => false,field:e => ({name:e}),type:() => "integer",values:async () => [],core:() => core,
    columns:() => ["p0","p1","p2","p3","p4"],order:() => "",write(){},refs:() => []},stop.signal,() => {});
  const flip = () => document.querySelector('#where rect[data-id="c3r0"]').dispatchEvent(new MouseEvent("click",{bubbles:true}));
  document.querySelectorAll(".field-tree,.query-views,.source-info,.ordering").forEach(n => { n.style.display = "none"; });
  let count = 0;
  try {
    for (let n = 1; n <= 5; n++) for (const shape of shapes(n)) for (let code = 0; code < 4**groups(shape); code++) {
      const text = write(shape,{row:0,code});
      core.where = text;
      grid.sync();
      // A change to the first condition writes the whole tree again.
      flip();
      const wanted = text.replace("p0 = 1","NOT (p0 = 1)"), a = js(wanted), b = js(core.where);
      for (let bits = 0; bits < 2**n; bits++) if (a(bits) !== b(bits)) throw Error(text+" became "+core.where);
      if (core.where !== wanted) throw Error(text+" was rewritten as "+core.where);
      if (document.querySelectorAll('#where rect[data-id^="c2r"]').length !== n+1) throw Error("rows of "+text);
      if (!(++count % 200)) await new Promise(r => setTimeout(r));
    }
    window.trees = String(count);
  } catch (e) { window.trees = e.message; }
  stop.abort();
})()`, nil))
	eventually(t, ctx, "trees", `!!window.trees`, 4*time.Minute)
	var got string
	run(t, ctx, chromedp.Evaluate(`window.trees`, &got))
	if got != "5521" {
		t.Fatal(got)
	}
}

// Groups made by dragging, cycled, nested and removed.
func TestCriteriaGroups(t *testing.T) {
	_, _, ctx := workspace(t, "")
	from := "SELECT id FROM example_party WHERE "
	want := func(name, where string) {
		t.Helper()
		eventually(t, ctx, name, is("sql()", from+where), 3*time.Second)
	}
	drag := func(col string, first, last int) chromedp.Action {
		return chromedp.ActionFunc(func(ctx context.Context) error {
			var at []float64
			row := func(n int) string {
				return `(() => { const b = document.querySelector('#where rect[data-id="c` + col + `r` + strconv.Itoa(n) + `"]').getBoundingClientRect(); return [b.x+b.width/2,b.y+b.height/2]; })()`
			}
			if err := chromedp.Evaluate(`document.querySelector('#where rect[data-id="c`+col+`r`+strconv.Itoa(first)+`"]').scrollIntoView({block:"center"}); [...`+row(first)+`,...`+row(last)+`]`, &at).Do(ctx); err != nil {
				return err
			}
			press := func(kind input.MouseType, x, y float64) error {
				return input.DispatchMouseEvent(kind, x, y).WithButton(input.Left).WithButtons(1).WithClickCount(1).Do(ctx)
			}
			if err := press(input.MousePressed, at[0], at[1]); err != nil {
				return err
			}
			for i := 1; i <= 8; i++ {
				if err := press(input.MouseMoved, at[0], at[1]+(at[3]-at[1])*float64(i)/8); err != nil {
					return err
				}
			}
			return press(input.MouseReleased, at[2], at[3])
		})
	}
	five := "id = 'p1' OR id = 'p2' OR id = 'p3' OR case_id = 'c1' OR case_id = 'c2'"
	run(t, ctx, chromedp.EmulateViewport(1500, 1300), typeSQL(from+five), drag("6", 0, 3))
	want("four rows grouped", "((id = 'p1' AND id = 'p2' AND id = 'p3' AND case_id = 'c1') OR case_id = 'c2')")
	run(t, ctx, drag("5", 1, 2))
	nested := "((id = 'p1' AND (id = 'p2' AND id = 'p3') AND case_id = 'c1') OR case_id = 'c2')"
	want("a group inside it", nested)
	run(t, ctx, drag("4", 2, 4))
	want("crossing groups are refused", nested)
	axeScan(t, ctx, "criteria groups", "body")
	// The connector goes twice through & AND, OR, NOT AND, NOT OR.
	inner := `[...document.querySelectorAll("#where [data-control]")].find(n => /^c5r1$/.test(n.dataset.control))`
	for round := 0; round < 2; round++ {
		for _, group := range []string{"(id = 'p2' AND id = 'p3')", "(id = 'p2' OR id = 'p3')", "NOT (id = 'p2' AND id = 'p3')", "NOT (id = 'p2' OR id = 'p3')", "(id = 'p2' AND id = 'p3')"} {
			run(t, ctx, chromedp.Evaluate(inner+`.focus()`, nil), chromedp.KeyEvent(kb.Enter))
			want("cycle to "+group, strings.Replace(nested, "(id = 'p2' AND id = 'p3')", group, 1))
		}
	}
	// A group's × removes the group and keeps its conditions.
	run(t, ctx, chromedp.Evaluate(`document.querySelectorAll("#where .criteria-subgroup-delete").length`, nil),
		chromedp.Evaluate(`[...document.querySelectorAll("#where .criteria-subgroup-delete")].sort((a,b) => a.getBoundingClientRect().y-b.getBoundingClientRect().y)[1].dispatchEvent(new MouseEvent("click",{bubbles:true}))`, nil))
	want("the inner group removed", "((id = 'p1' AND id = 'p2' AND id = 'p3' AND case_id = 'c1') OR case_id = 'c2')")
	run(t, ctx, chromedp.Evaluate(`document.querySelector("#where .criteria-subgroup-delete").dispatchEvent(new MouseEvent("click",{bubbles:true}))`, nil))
	want("the outer group removed", "("+five+")")
}

// Link and lookup tables fold into the tables that use them.
func TestFoldedTables(t *testing.T) {
	_, _, ctx := workspace(t, `INSERT INTO editor_column VALUES
 ('example_tag','id',1,'uuid',false,1),('example_tag','label',2,'text',false,0),
 ('example_case_tag','case_id',1,'uuid',false,1),('example_case_tag','tag_id',2,'uuid',false,2);
 INSERT INTO editor_link VALUES ('example_case_tag','tag_case',1,'case_id','example_case','id'),('example_case_tag','tag_tag',1,'tag_id','example_tag','id')`)
	q := chromedp.ByQuery
	want := func(name, expression string) { t.Helper(); eventually(t, ctx, name, expression, 4*time.Second) }
	heads := `shown("#tvw .tree-table-header").map(n => n.textContent).join()`
	want("the link table is folded", is(heads, "example_case,example_party,example_tag,example_fee")+` || `+is(heads, "example_case,example_fee,example_party,example_tag"))
	run(t, ctx, typeSQL("SELECT caption FROM example_case"), clickShown(`.toggle-btn[aria-label^="♦ example_tag"]`), chromedp.Evaluate(`box("example_tag.label").click()`, nil))
	joined := "SELECT example_case.caption, example_tag.label AS example_tag_label FROM example_case LEFT OUTER JOIN example_case_tag ON example_case.id = example_case_tag.case_id LEFT OUTER JOIN example_tag ON example_case_tag.tag_id = example_tag.id"
	want("through the link table", is("sql()", joined))
	axeScan(t, ctx, "folded tables", "body")
	run(t, ctx, chromedp.Click("#show-all", q))
	want("the eye shows it, with the same selection", `document.querySelector("#show-all").getAttribute("aria-pressed")==="true" && `+heads+`.includes("example_case_tag") && ticked()==="example_case.caption,example_tag.label" && `+is("sql()", joined))
	run(t, ctx, chromedp.Click("#show-all", q))
	want("and folds it again", `!`+heads+`.includes("example_case_tag") && ticked()==="example_case.caption,example_tag.label" && `+is("sql()", joined))
	run(t, ctx, chromedp.Evaluate(`box("example_tag.label").click()`, nil))
	want("both joins leave with the column", is("sql()", "SELECT caption FROM example_case"))
	// SQL that returns a folded column opens the eye.
	run(t, ctx, typeSQL("SELECT example_case.caption, example_case_tag.tag_id FROM example_case LEFT JOIN example_case_tag ON example_case.id = example_case_tag.case_id"))
	want("nothing the query returns is hidden", `document.querySelector("#show-all").getAttribute("aria-pressed")==="true" && ticked()==="example_case.caption,example_case_tag.tag_id"`)

	// A table marked as a lookup stands in for the key that points to it.
	run(t, ctx, typeSQL("SELECT id FROM example_party"), chromedp.Click("#show-all", q), chromedp.SetValue("#extract-source", "example_party", q))
	run(t, ctx, chromedp.Evaluate(`(() => { const n = [...document.querySelectorAll('#tvw [data-object="example_case"]')][0]; n.click(); })()`, nil), chromedp.WaitVisible(`#propbox select[aria-label=LookupTable]`, q), chromedp.SetValue(`#propbox select[aria-label=LookupTable]`, "True", q))
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#tvw [data-object="example_party"]').click()`, nil), typeSQL("SELECT id FROM example_party"))
	want("its text column is listed by the table's name", `shown('#tvw [data-object="example_case.caption"]').some(n => n.textContent==="example_case") && !box("example_party.case_id")`)
	run(t, ctx, chromedp.Evaluate(`box("example_case.caption").click()`, nil))
	want("and joins it", is("sql()", "SELECT example_party.id, example_case.caption AS example_case_caption FROM example_party LEFT OUTER JOIN example_case ON example_party.case_id = example_case.id"))
}

// Queries open beside the definition, each with its own state.
func TestQueryTabs(t *testing.T) {
	_, _, ctx := workspace(t, "")
	q := chromedp.ByQuery
	want := func(name, expression string) { t.Helper(); eventually(t, ctx, name, expression, 4*time.Second) }
	run(t, ctx, typeSQL("SELECT id FROM example_party WHERE id = 'p1'"))
	want("the definition is first", is("tabsOpen()", "*E-filing")+` && !document.querySelector("#close-query")`)
	run(t, ctx, chromedp.Click("#new-query", q))
	want("a new, empty query", is("tabsOpen()", "E-filing|*Query 2")+` && sql()==="" && ticked()==="" && cells()==="+"`)
	run(t, ctx, chromedp.Evaluate(`document.querySelector('#tvw [data-object="example_case"]').click()`, nil), typeSQL("SELECT caption FROM example_case ORDER BY caption DESC"))
	want("its own result", is("result()", "Example Guardianship|Example Estate"))
	run(t, ctx, chromedp.Click("#new-query", q), typeSQL("SELECT case_id FROM example_party"))
	want("a third", is("tabsOpen()", "E-filing|Query 2|*Query 3"))
	want("only the open one closes", `document.querySelectorAll("#close-query").length===1 && document.querySelector("#close-query").getAttribute("aria-label")==="Close: Query 3"`)
	axeScan(t, ctx, "open queries", "body")
	run(t, ctx, chromedp.Evaluate(`document.querySelectorAll(".query-list [aria-pressed]")[1].click()`, nil))
	want("each keeps its SQL, tree and sort", is("sql()", "SELECT caption FROM example_case ORDER BY caption DESC")+` && ticked()==="example_case.caption" && document.querySelector("#orderby").textContent.includes("captionDESC")`)
	want("the name can be edited", `document.querySelector("#propbox input[aria-label=Name]")?.value==="Query 2"`)
	run(t, ctx, chromedp.SetValue("#propbox input[aria-label=Name]", "Captions", q), chromedp.Evaluate(`document.querySelector("#propbox input[aria-label=Name]")?.dispatchEvent(new Event("change",{bubbles:true}))`, nil))
	want("renamed", is("tabsOpen()", "E-filing|*Captions|Query 3"))
	run(t, ctx, chromedp.Click("#close-query", q))
	want("closing goes to the next", is("tabsOpen()", "E-filing|*Query 3")+` && sql()==="SELECT case_id FROM example_party"`)
	run(t, ctx, chromedp.Click("#close-query", q))
	want("then to the definition", is("tabsOpen()", "*E-filing")+` && sql()==="SELECT id FROM example_party WHERE id = 'p1'" && cells().startsWith("id|=|p1")`)
	// Search opens a saved query in a tab and leaves the definition alone.
	run(t, ctx, chromedp.SendKeys("#query-search", "caseload", q), chromedp.WaitVisible("#query-search-results button", q))
	axeScan(t, ctx, "query search", "body")
	run(t, ctx, chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent(kb.Enter))
	want("found query", `/^E-filing\|\*./.test(tabsOpen()) && /^(SELECT|WITH)/i.test(sql()) && document.querySelector("#query-search-results").hidden`)
	run(t, ctx, chromedp.Click("#save", q))
	want("Save publishes the definition", `document.querySelector("#panel-definition").textContent.includes("Revision 1")`)
	var saved string
	run(t, ctx, chromedp.Evaluate(`fetch("/data/api/v1/data/integrations/efiling/outgoing").then(r => r.text())`, &saved, chromedp.EvalAsValue, awaitPromise))
	if !strings.Contains(saved, "FROM example_party") {
		t.Fatalf("published %s", saved)
	}
}

// Unsaved queries are kept for the person who typed them.
func TestQueryDrafts(t *testing.T) {
	base, db, ctx := workspace(t, "")
	q := chromedp.ByQuery
	want := func(name, expression string) { t.Helper(); eventually(t, ctx, name, expression, 7*time.Second) }
	kept := func() []string {
		var body []byte
		if db.Pool.QueryRow(t.Context(), `SELECT body FROM editor_draft WHERE definition='outgoing/efiling'`).Scan(&body) != nil {
			return nil
		}
		var d struct{ Queries []struct{ Name, SQL string } }
		if err := json.Unmarshal(body, &d); err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, one := range d.Queries {
			list = append(list, one.SQL)
		}
		return list
	}
	holds := func(name string, sql ...string) {
		t.Helper()
		if got := strings.Join(kept(), " | "); got != strings.Join(sql, " | ") {
			t.Fatalf("%s: kept %q", name, got)
		}
	}
	// Typing waits four seconds from the last key. Unfinished SQL is not kept.
	run(t, ctx, typeSQL("SELECT id FROM example_party"), chromedp.Sleep(2*time.Second), typeSQL("SELECT id FROM example_party WHERE id = 'p1'"), chromedp.Sleep(2500*time.Millisecond))
	holds("still typing")
	want("kept", is("draft()", "Draft saved"))
	holds("typed", "SELECT id FROM example_party WHERE id = 'p1'")
	for _, text := range []string{"SELECT id FROM example_party WHERE", "SELECT nope FROM example_party", "SELECT 1; DELETE FROM example_party", ""} {
		run(t, ctx, typeSQL(text))
		want("refused: "+text, `draft().startsWith("Draft not saved")`)
		holds("last good draft", "SELECT id FROM example_party WHERE id = 'p1'")
	}
	// Text being composed is not finished text.
	run(t, ctx, chromedp.Evaluate(`document.querySelector("#sqlstmt").dispatchEvent(new CompositionEvent("compositionstart"))`, nil), typeSQL("SELECT id FROM example_party"), chromedp.Sleep(4500*time.Millisecond))
	holds("composing", "SELECT id FROM example_party WHERE id = 'p1'")
	run(t, ctx, chromedp.Evaluate(`document.querySelector("#sqlstmt").dispatchEvent(new CompositionEvent("compositionend"))`, nil))
	want("composed", is("draft()", "Draft saved"))
	// Any other change is kept at once, and other queries with it.
	run(t, ctx, chromedp.Evaluate(`box("example_party.case_id").click()`, nil), chromedp.Sleep(700*time.Millisecond))
	holds("tick", "SELECT id, case_id\nFROM example_party;")
	run(t, ctx, chromedp.Click("#new-query", q), typeSQL("SELECT caption FROM example_case"))
	want("second query", is("draft()", "Draft saved"))

	open(t, ctx, base+"/data/#outgoing/efiling/definition")
	want("everything comes back", is("tabsOpen()", "E-filing|*Query 2")+` && sql()==="SELECT caption FROM example_case" && ticked()==="example_case.caption" && draft().startsWith("Unsaved changes restored.")`)
	axeScan(t, ctx, "restored draft", "body")
	run(t, ctx, chromedp.Evaluate(`document.querySelectorAll(".query-list [aria-pressed]")[0].click()`, nil))
	want("with its tree", is("ticked()", "example_party.id,example_party.case_id"))
	run(t, ctx, chromedp.Click("#save", q))
	want("published", `document.querySelector("#panel-definition").textContent.includes("Revision 1")`)
	eventuallyKept(t, func() bool { return len(kept()) == 2 })
	run(t, ctx, chromedp.Evaluate(`document.querySelectorAll(".query-list [aria-pressed]")[1].click()`, nil), chromedp.Click("#close-query", q))
	eventuallyKept(t, func() bool { return kept() == nil })

	run(t, ctx, chromedp.Evaluate(`box("example_party.id").click()`, nil))
	eventuallyKept(t, func() bool { return len(kept()) == 1 })
	open(t, ctx, base+"/data/#outgoing/efiling/definition")
	want("restored again", `!!document.querySelector("#discard-draft") && ticked()==="example_party.case_id"`)
	run(t, ctx, chromedp.Click("#discard-draft", q))
	want("discarded", `!document.querySelector("#discard-draft") && ticked()==="example_party.id,example_party.case_id"`)
	eventuallyKept(t, func() bool { return kept() == nil })
}

func eventuallyKept(t *testing.T, done func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the draft did not change")
		}
	}
}

// Modify opens the editor under the report's own name, in both languages.
func TestModifyKeepsTheName(t *testing.T) {
	base, _, ctx := dataSite(t)
	q := chromedp.ByQuery
	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible(".tile", q), chromedp.Evaluate(`location.hash = "caseload"`, nil), chromedp.WaitVisible("#query", q))
	var name string
	edit := chromedp.Evaluate(`(() => { const s = document.querySelector("#sqlstmt"); s.value = "SELECT caption AS renamed FROM caseload LIMIT 1"; s.dispatchEvent(new Event("input", {bubbles:true})); })()`, nil)
	run(t, ctx, chromedp.Text("h1", &name, q))
	eventually(t, ctx, "the link", is(`document.querySelector("#query").textContent`, "Modify"), time.Second)
	for _, control := range []string{"#query", "#clone"} {
		run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/data/#caseload"), chromedp.Click(control, q), chromedp.WaitVisible("#tvw", q))
		eventually(t, ctx, control+" keeps the name", is(`document.querySelector("h1").textContent`, name)+` && document.querySelector(".query-list [aria-pressed]").textContent===`+strconv.Quote(name)+` && !/Clone report|Edit report/.test(document.body.innerText)`, 4*time.Second)
	}
	// What someone leaves unsaved in a clone stays with the clone.
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/data/#caseload"), chromedp.Click("#clone", q), chromedp.WaitVisible("#tvw", q), edit)
	eventually(t, ctx, "the clone's draft", `document.querySelector(".query").textContent.includes("Draft saved")`, 8*time.Second)
	run(t, ctx, chromedp.Click("#cancel", q), chromedp.WaitVisible("#query", q), chromedp.Click("#query", q), chromedp.WaitVisible("#tvw", q), chromedp.Sleep(time.Second))
	eventually(t, ctx, "not in the original", `!document.querySelector("#sqlstmt").value.includes("renamed")`, time.Second)
	run(t, ctx, chromedp.Click("#cancel", q), chromedp.WaitVisible("#clone", q), chromedp.Click("#clone", q), chromedp.WaitVisible("#tvw", q))
	eventually(t, ctx, "back in the clone", `document.querySelector("#sqlstmt").value.includes("renamed")`, 3*time.Second)
	// Publish changes the report itself, not a copy; Cancel changes nothing.
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/data/#caseload"), chromedp.Click("#query", q), chromedp.WaitVisible("#tvw", q))
	eventually(t, ctx, "the buttons", `document.querySelector("#save").textContent==="Publish" && document.querySelector("#cancel").textContent==="Cancel" && !document.querySelector("#name")`, 4*time.Second)
	axeScan(t, ctx, "modify a report", "body")
	run(t, ctx, edit, chromedp.Click("#cancel", q), chromedp.WaitVisible("#query", q))
	eventually(t, ctx, "cancelled", `catalog.originals.length===0`, 3*time.Second)
	run(t, ctx, chromedp.Click("#query", q), chromedp.WaitVisible("#tvw", q), edit, chromedp.Click("#save", q), chromedp.WaitVisible("#query", q), chromedp.Click("[data-mode=listing]", q))
	eventually(t, ctx, "published to the original", `location.hash==="#caseload" && document.querySelector("th").textContent==="renamed" && document.querySelector("main").textContent.includes("Modified · Revision 1") && catalog.copies.length===0 && !document.querySelector("#edit")`, 5*time.Second)
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/data/"), chromedp.WaitVisible(".tile", q))
	eventually(t, ctx, "one tile, marked", `document.querySelectorAll('a[href="#caseload"]').length===1 && document.querySelector('a[href="#caseload"]').textContent.includes("Modified")`, 3*time.Second)
	run(t, ctx, chromedp.Evaluate(`location.hash = "caseload"`, nil), chromedp.WaitVisible("#query", q))
	run(t, ctx, chromedp.Evaluate(`localStorage.setItem("lang","es"); [...document.querySelectorAll("header button")].find(b => b.textContent==="Español")?.click()`, nil), chromedp.WaitVisible("#query", q))
	eventually(t, ctx, "in Spanish", is(`document.querySelector("#query").textContent`, "Modificar"), 3*time.Second)
}

// The tour points at each area and changes nothing. A panel's edge resizes it.
func TestTourAndPanelSize(t *testing.T) {
	_, _, ctx := workspace(t, "")
	q := chromedp.ByQuery
	want := func(name, expression string) { t.Helper(); eventually(t, ctx, name, expression, 3*time.Second) }
	run(t, ctx, typeSQL("SELECT id FROM example_party"), chromedp.Focus("#tour", q), chromedp.KeyEvent(kb.Enter), chromedp.WaitVisible(".query-tour", q))
	want("first step", `document.querySelector("#tour-title").textContent==="Selection area" && document.querySelector(".tour-card").contains(document.activeElement)`)
	axeScan(t, ctx, "tour", ".query-tour")
	for i := 2; i <= 6; i++ {
		run(t, ctx, chromedp.KeyEvent(kb.Enter))
		want("step "+strconv.Itoa(i), `(() => { const c = document.querySelector(".tour-card"), b = c.getBoundingClientRect(); return c.textContent.includes("Step `+strconv.Itoa(i)+` of 6") && b.left>=0 && b.top>=0 && b.right<=innerWidth && b.bottom<=innerHeight; })()`)
	}
	run(t, ctx, chromedp.KeyEvent(kb.Enter))
	want("closed", `!document.querySelector(".query-tour") && document.activeElement.id==="tour" && sql()==="SELECT id FROM example_party"`)
	run(t, ctx, chromedp.KeyEvent(kb.Enter), chromedp.WaitVisible(".query-tour", q), chromedp.KeyEvent(kb.Escape))
	want("Escape closes it", `!document.querySelector(".query-tour")`)

	run(t, ctx, typeSQL("SELECT id FROM example_party UNION SELECT id FROM example_case"), chromedp.WaitVisible("#query-panels .panel-grip", q))
	grip := `document.querySelector("#query-panels .panel-grip")`
	body := grip + `.closest("section").querySelector("[style*=max-height]")`
	run(t, ctx, chromedp.Focus("#query-panels .panel-grip", q), chromedp.KeyEvent(kb.ArrowUp))
	want("smaller from the keyboard", `!!`+body+` && parseInt(`+body+`.style.maxHeight)===Number(`+grip+`.getAttribute("aria-valuenow"))`)
	run(t, ctx, chromedp.Evaluate(`window.before = parseInt(`+body+`.style.maxHeight); (() => {
  const n = `+grip+`, b = n.getBoundingClientRect(), fire = (type,y,on) => on.dispatchEvent(new PointerEvent(type,{bubbles:true,cancelable:true,clientX:b.x+5,clientY:b.y+5+y}));
  fire("pointerdown",0,n); fire("pointermove",3,document); window.small = parseInt(`+body+`.style.maxHeight); fire("pointermove",-30,document); fire("pointerup",-30,document);
})()`, nil))
	want("dragged, past a few pixels", `small===before && parseInt(`+body+`.style.maxHeight)<before`)
}

// Grouping and its conditions work from the keyboard, like Criteria.
func TestGroupingConditions(t *testing.T) {
	_, _, ctx := workspace(t, "")
	q := chromedp.ByQuery
	want := func(name, rest string) {
		t.Helper()
		eventually(t, ctx, name, is("sql()", "SELECT case_id, count(*) AS n FROM example_party"+rest), 4*time.Second)
	}
	run(t, ctx, typeSQL("SELECT case_id, count(*) AS n FROM example_party"), chromedp.Evaluate(`[...document.querySelectorAll(".criteria button")].find(b => b.textContent==="Grouping").click()`, nil),
		chromedp.Focus("#grouping .grouping-gb-row input", q), chromedp.KeyEvent(kb.ArrowDown))
	axeScan(t, ctx, "grouping list", "body")
	run(t, ctx, chromedp.KeyEvent(kb.Enter), chromedp.KeyEvent(kb.Tab))
	want("group by", " GROUP BY case_id")
	eventually(t, ctx, "groups", is("result()", "c1,2|c2,1"), 4*time.Second)
	run(t, ctx, chromedp.Click("#grouping .grouping-add-bar", q), chromedp.WaitVisible("#grouping .grouping-having-row", q),
		chromedp.SendKeys("#grouping .grouping-having-field input", "count(*)", q), chromedp.KeyEvent(kb.Tab))
	want("a condition without a value filters nothing", " GROUP BY case_id")
	run(t, ctx, chromedp.SetValue("#grouping .grouping-having-op", ">=", q), chromedp.Evaluate(`document.querySelector("#grouping .grouping-having-op").dispatchEvent(new Event("change"))`, nil),
		chromedp.SendKeys("#grouping .grouping-having-value", "2"+kb.Enter, q))
	want("having", " GROUP BY case_id HAVING count(*) >= 2")
	eventually(t, ctx, "one group", is("result()", "c1,2"), 4*time.Second)
	run(t, ctx, chromedp.SetValue("#grouping .grouping-having-op", "IN", q), chromedp.Evaluate(`document.querySelector("#grouping .grouping-having-op").dispatchEvent(new Event("change"))`, nil))
	want("a list", " GROUP BY case_id HAVING count(*) IN (2)")
	run(t, ctx, chromedp.Evaluate(`document.querySelector("#grouping .grouping-having-value").value = ""`, nil), chromedp.SendKeys("#grouping .grouping-having-value", "1, 2"+kb.Enter, q))
	want("typed list", " GROUP BY case_id HAVING count(*) IN (1, 2)")
}

// Nothing in the binder takes a file, and the address that used to is gone.
func TestNoUploads(t *testing.T) {
	base, _, ctx := dataSite(t)
	q := chromedp.ByQuery
	none := `!document.querySelector("input[type=file]")`
	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible(".tile", q))
	eventually(t, ctx, "no file input on the binder", none+` && !document.querySelector("#open-file")`, 3*time.Second)
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/data/#file"))
	eventually(t, ctx, "no page for a file", `!document.querySelector("#tvw") && document.querySelector("main h1") && `+none, 3*time.Second)
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/data/#caseload"), chromedp.Click("#query", q), chromedp.WaitVisible("#tvw", q))
	eventually(t, ctx, "no file input in the editor", none, 3*time.Second)
}

// The light theme is the workspace's choice, readable in every area.
func TestDataLightTheme(t *testing.T) {
	base, _, ctx := dataSite(t)
	q := chromedp.ByQuery
	want := func(name, expression string) { t.Helper(); eventually(t, ctx, name, expression, 4*time.Second) }
	run(t, ctx, chromedp.Navigate(base+"/data/"), chromedp.WaitVisible(".tile", q), chromedp.Click("#theme", q))
	want("light", `document.documentElement.dataset.theme==="light" && localStorage.getItem("openxcms.theme")==="light" && document.querySelector("#theme").textContent==="Dark theme" && getComputedStyle(document.body).backgroundColor==="rgb(243, 245, 249)"`)
	axeScan(t, ctx, "light binder", "body")
	run(t, ctx, chromedp.Navigate("about:blank"), chromedp.Navigate(base+"/data/#caseload"), chromedp.WaitVisible(".charts", q))
	axeScan(t, ctx, "light report", "body")
	open(t, ctx, base+"/data/#outgoing/efiling/definition")
	run(t, ctx, typeSQL("SELECT id, case_id FROM example_party WHERE (id = 'p1' OR id = 'p2') AND case_id = 'c1' ORDER BY id"))
	want("kept after loading", `document.documentElement.dataset.theme==="light" && result()==="p1,c1|p2,c1"`)
	axeScan(t, ctx, "light editor", "body")
	run(t, ctx, edit("c0r0"), chromedp.WaitVisible("body > .criteria-combo-list", q), chromedp.KeyEvent(kb.ArrowDown))
	axeScan(t, ctx, "light list", "body")
	run(t, ctx, chromedp.KeyEvent(kb.Escape), chromedp.Click("#tour", q), chromedp.WaitVisible(".query-tour", q))
	axeScan(t, ctx, "light tour", ".query-tour")
	run(t, ctx, chromedp.KeyEvent(kb.Escape), chromedp.Click("#page-dashboard", q), chromedp.WaitVisible("#panel-dashboard .card", q))
	axeScan(t, ctx, "light integration", "body")
	run(t, ctx, chromedp.Click("#page-definition", q), chromedp.WaitVisible("#where", q), chromedp.Click("#theme", q))
	bar := `getComputedStyle(document.querySelector("#where .criteria-add-bar rect, #where rect[data-id=c0r3]")).fill`
	want("the grid follows at once", `document.documentElement.dataset.theme==="dark" && `+bar+`!=="rgb(238, 240, 242)"`)
}
