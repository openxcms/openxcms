package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"openxcms/internal/api"
	"openxcms/internal/forms"
	"openxcms/internal/processor"
	"openxcms/internal/queue"
)

// Exercise the generated page, websocket, API, queue and processor together.
// Only authentication is simulated. No development fallback is registered.
func TestBrowserFilesOnWritePath(t *testing.T) {
	t.Run("receipt", func(t *testing.T) { fileInBrowser(t, false) })
	t.Run("lost commit acknowledgment", func(t *testing.T) { fileInBrowser(t, true) })
}

func fileInBrowser(t *testing.T, loseReply bool) {
	chrome := os.Getenv("OPENXCMS_CHROME")
	if chrome == "" {
		t.Skip("set OPENXCMS_CHROME for the browser write path")
	}
	wp := newWritePath(t)
	if loseReply {
		wp.proc.Fault = func(point string, c queue.Command) error {
			if point == processor.FaultAfterCommit && c.Body.Type == "filing.submit" {
				return errInjected
			}
			return nil
		}
	}
	files, err := forms.GeneratePage(wp.lib, forms.PageOptions{Logo: forms.BuiltinLogo}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	srv := api.New(api.Config{Queue: wp.queue, Replica: wp.replica, Forms: wp.lib, Auth: api.DevSessions{Replica: wp.replica}, Objects: shaky{wp.objects}, Staging: shaky{wp.objects}})
	ctx, cancel := context.WithTimeout(wp.ctx, time.Minute)
	defer cancel()
	go srv.Run(ctx)
	go wp.proc.Run(ctx)
	mux := http.NewServeMux()
	mux.Handle("/api/", srv)
	mux.Handle("/", http.FileServer(http.Dir(dir)))
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: api.DevCookie, Value: celia, Path: "/"})
		}
		mux.ServeHTTP(w, r)
	}))
	defer hs.Close()
	alloc, stop := chromedp.NewExecAllocator(ctx, append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.WindowSize(1440, 900))...)
	defer stop()
	browser, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	if err := chromedp.Run(browser, chromedp.Navigate(hs.URL+"/#packet=GC-PETITION-PACKET"), chromedp.WaitVisible("#packet-GC-PETITION-PACKET .paper", chromedp.ByQuery),
		chromedp.Evaluate(`(()=>{
  const seen=new Set();
  for(const field of document.querySelectorAll('#packet-GC-PETITION-PACKET [data-field]')){
   if(field.closest('[hidden]'))continue;
   if(field.type==='radio'||field.type==='checkbox'){
    if(!seen.has(field.name)){field.click();seen.add(field.name)}
   }else if(!field.value){
    field.value=({date:'1950-02-03',number:'2',money:'85000',email:'filer@example.test',tel:'555-0100'})[field.dataset.type]||'Fictional '+field.dataset.field;
    field.dispatchEvent(new Event('input',{bubbles:true}));
   }
  }
 })()`, nil),
		chromedp.Focus("#packet-GC-PETITION-PACKET .submit", chromedp.ByQuery), chromedp.KeyEvent(kb.Enter)); err != nil {
		t.Fatal(err)
	}
	if loseReply {
		var requestID string
		if err := chromedp.Run(browser,
			chromedp.Poll(`document.querySelector('#packet-GC-PETITION-PACKET .errors').textContent.includes('Court staff must verify')`, nil),
			chromedp.Evaluate(`JSON.parse(sessionStorage.getItem('natcms.filingDrafts.')).drafts['GC-PETITION-PACKET'].requestId`, &requestID),
			chromedp.Evaluate(`(() => {
				const section = document.querySelector('#packet-GC-PETITION-PACKET');
				section.querySelector('.errors').textContent = '';
				const input = section.querySelector('input[type=text][data-field]');
				input.value = 'Updated name';
				input.dispatchEvent(new Event('input', {bubbles:true}));
				section.querySelector('.submit').click();
			})()`, nil),
			chromedp.Poll(`document.querySelector('#packet-GC-PETITION-PACKET .errors').textContent.includes('Court staff must verify')`, nil),
		); err != nil {
			t.Fatal(err)
		}
		wp.waitReplica(t, "")
		if requestID == "" || wp.count(t, wp.queue.Pool, "SELECT count(*) FROM command WHERE command_type='filing.submit'") != 1 ||
			wp.count(t, wp.replica.Pool, "SELECT count(*) FROM command_receipt WHERE request_id=$1 AND outcome='committed'", requestID) != 1 {
			t.Fatal("uncertain filing did not retain its single committed request")
		}
		return
	}
	var receipt string
	if err := chromedp.Run(browser, chromedp.WaitVisible("#receipt .receipt-number", chromedp.ByQuery),
		chromedp.Text("#receipt .receipt-number", &receipt, chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	if receipt == "" || wp.count(t, wp.replica.Pool, "SELECT count(*) FROM filing WHERE receipt_number=$1 AND status='received'", receipt) != 1 {
		t.Fatal("browser receipt did not match a single received filing")
	}
}
