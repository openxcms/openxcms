package forms

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"openxcms/ui/brand"

	"openxcms/internal/webclient"
)

//go:embed runtime/forms.js
var formsJS []byte

var runtimeJS = webclient.WithCommands(formsJS)

//go:embed runtime/forms.css
var formsCSS []byte

var runtimeCSS = webclient.WithSessionStyles(formsCSS)

//go:embed runtime/theme.js
var themeJS []byte

// PageMessages are the filing page's own texts. Localize replaces them.
var PageMessages = map[string]string{
	"helpClose":             "Close field help",
	"sessionEnding":         "You will be signed out soon",
	"sessionEndingText":     "You have not used the system for a while. You will be signed out at {time} unless you stay signed in.",
	"sessionLimitText":      "This session reaches its time limit at {time}. Sign in again to keep working. Finish or save what you are doing first.",
	"sessionExtendFailed":   "The court's server did not answer. Trying again.",
	"staySignedIn":          "Stay signed in",
	"sessionEnded":          "You were signed out",
	"sessionEndedText":      "Your session ended. Sign in again to continue where you left off.",
	"signInAgain":           "Sign in again",
	"notNow":                "Not now",
	"pageTitle":             "Court forms",
	"heading":               "File court forms",
	"intro":                 "Choose a packet. Fill in every form in it, then submit the packet as one filing. Your draft stays in this tab until you file, close the tab, or change users.",
	"fictional":             "These are fictional test forms for OPEN x CMS development. Do not enter real information.",
	"start":                 "Start",
	"allForms":              "All packets",
	"packetOpening":         "Opening the packet…",
	"packetFailed":          "The packet could not be opened. Check your connection and try again.",
	"packetRetry":           "Try again",
	"formsInPacket":         "Forms in this packet",
	"optional":              "optional",
	"include":               "Include this form",
	"submit":                "Submit packet",
	"submitting":            "Submitting…",
	"clear":                 "Clear answers",
	"confirmClear":          "Clear every answer in this packet?",
	"fixThese":              "Fix these problems before you submit:",
	"required":              "{label} is required.",
	"date":                  "{label} must be a date.",
	"number":                "{label} must be a whole number.",
	"money":                 "{label} must be an amount in dollars, such as 1250.00.",
	"email":                 "{label} must be an email address.",
	"tel":                   "{label} must be a phone number.",
	"tooLong":               "{label} is limited to {max} characters.",
	"rejected":              "The court did not accept the filing: {reason}",
	"awaitingVerification":  "Submission awaiting verification",
	"reconciliationPending": "Court staff must verify the outcome. Do not submit a new request.",
	"offline":               "The filing outcome is unknown. Check your connection and submit the same packet again.",
	"filed":                 "Filed",
	"receiptIntro":          "The court received your filing. Keep the receipt number; the clerk reviews the filing before a case is opened.",
	"receipt":               "Receipt",
	"filingTitle":           "Filing",
	"formsFiled":            "Forms",
	"fileMore":              "File more forms",
	// Attachments (ADR 0020).
	"attachments":       "Attachments",
	"attachIntro":       "Add supporting documents as PDF files, up to {mb} MB each and {max} in all. Each file must finish uploading and be verified by the court before you can submit.",
	"attachAdd":         "Add PDF files",
	"attachNone":        "No attachments.",
	"attachDescription": "Description",
	"attachRemove":      "Remove",
	"attachRemoveNamed": "Remove {name}",
	"attachRetry":       "Retry",
	"attachRetryNamed":  "Retry {name}",
	"attachProgress":    "Upload of {name}",
	"attachChecking":    "Checking the file…",
	"attachUploading":   "Uploading… {percent}%",
	"attachVerifying":   "Checking with the court…",
	"attachVerified":    "Received and verified by the court",
	"attachFailed":      "Not received: {reason}",
	"attachNotPdf":      "only PDF files can be attached.",
	"attachTooBig":      "the file is larger than {mb} MB.",
	"attachTooMany":     "A filing may have at most {max} attachments.",
	"attachMismatch":    "the court received a different file. Retry.",
	"attachGone":        "the court no longer holds this file. Remove it and add it again.",
	"attachOffline":     "the upload did not finish. Check your connection and retry.",
	"attachAnnounce":    "{name}: {state}",
	"attachWait":        "{name} is still uploading. Wait until the court has verified it.",
	"attachFix":         "{name} was not received. Retry or remove it.",
	"attachNoTitle":     "Describe the attachment {name}.",
	"clerk":             "Clerk workspace",
	"themeToggle":       "Light or dark theme",
	"themeLight":        "Light theme",
	"themeDark":         "Dark theme",
	// The simple layout (ADR 0061).
	"layoutSimple": "Simple layout",
	"layoutPage":   "Page layout",
}

// OrderPageMessages replace page texts on the judicial officers' order
// page (PageOptions.Orders, ADR 0032).
var OrderPageMessages = map[string]string{
	"pageTitle":             "Court orders",
	"heading":               "Sign court orders",
	"intro":                 "Open an order from a case in the workspace: select the case, then Sign an order. Complete the order, then sign it. The clerk enters the signed order on the case.",
	"formsInPacket":         "Order",
	"submit":                "Sign order",
	"submitting":            "Signing…",
	"signNote":              "Signing applies your electronic signature, with today's date and time, to this order. You cannot change it afterward.",
	"stampLabel":            "Stamp the order",
	"stampChoose":           "Choose a ruling",
	"stampMissing":          "Choose the ruling to stamp on the order.",
	"stamp_granted":         "Granted",
	"stamp_granted_in_part": "Granted in part",
	"stamp_denied":          "Denied",
	"rejected":              "The court did not accept the signature: {reason}",
	"offline":               "Whether the order was signed is unknown. Check your connection and sign again; the same order is never signed twice.",
	"filed":                 "Signed",
	"receiptIntro":          "The order is signed and waits for the clerk to enter it. Its archival copy is kept as PDF/A.",
	"receipt":               "Case number",
	"filingTitle":           "Order",
	"formsFiled":            "Forms",
	"fileMore":              "All orders",
	"noCase":                "Open this order from a case in the workspace, so the court knows which case it is for.",
	"draftFailed":           "The order's draft could not be loaded. You can still complete it.",
	"keep":                  "Keep on the bench",
	"keepFor":               "On the bench of",
	"keptReady":             "Kept on the bench of {name}, ready to sign. It is not signed.",
	"keptPart":              "Kept on the bench of {name}. Answers still needed: {n}. It is not signed.",
	"keptFailed":            "The order was not kept. Check your connection and try again.",
	"keptChanged":           "Someone changed this order after you opened it. Open it again from the bench.",
	"keptMissing":           "This prepared order is no longer on the bench, or you may not see it.",
}

// BuiltinLogo selects the inline OPEN x CMS mark for the filing page.
const BuiltinLogo = "builtin:natcms"

// PageOptions configure the generated filing page.
type PageOptions struct {
	APIBase   string // prefix for API paths, such as /workspace
	HomeHref  string // the logo and product name link here
	ClerkHref string // link to the clerk workspace
	Logo      string // BuiltinLogo, a custom image URL, or empty to hide the mark
	Lang      string // the page's language, such as en or es
	// Orders generates the judicial officers' order page: only order
	// packets (packetSpec 5), signed with order.sign for a case the
	// workspace names. The filing page never offers them.
	Orders bool
}

var reSafeURL = regexp.MustCompile(`^(/|\./|\.\./|https://)[^"'<>\s]*$|^[a-z0-9][^"'<>\s:]*$`)

// GeneratePage renders the filing page: the list of packets, and a file for
// each packet, read when it is opened (ADR 0066), with each form fillable in
// the browser, submitted together as one filing command.
func GeneratePage(lib *Library, opt PageOptions, msgs, pageMsgs map[string]string) (map[string][]byte, error) {
	if msgs == nil {
		msgs = Messages
	}
	if pageMsgs == nil {
		pageMsgs = PageMessages
	}
	if opt.Orders {
		merged := map[string]string{}
		for k, v := range pageMsgs {
			merged[k] = v
		}
		for k, v := range OrderPageMessages {
			if _, ok := merged[k]; !ok || pageMsgs[k] == PageMessages[k] {
				merged[k] = v
			}
		}
		pageMsgs = merged
	}
	if opt.Lang == "" {
		opt.Lang = "en"
	}
	links := map[string]string{"home": opt.HomeHref, "clerk": opt.ClerkHref}
	if opt.Logo != BuiltinLogo {
		links["logo"] = opt.Logo
	}
	for name, u := range links {
		if u != "" && !reSafeURL.MatchString(u) {
			return nil, fmt.Errorf("%s link %q must be a relative path, a site path, or an https:// address", name, u)
		}
	}
	if opt.APIBase != "" && (!strings.HasPrefix(opt.APIBase, "/") || strings.HasSuffix(opt.APIBase, "/") || !reSafeURL.MatchString(opt.APIBase)) {
		return nil, fmt.Errorf("api base %q must start with / and not end with /", opt.APIBase)
	}
	m := func(k string) string { return esc(pageMsgs[k]) }
	sum := sha256.Sum256(append(append(append([]byte{}, runtimeJS...), runtimeCSS...), themeJS...))
	ver := hex.EncodeToString(sum[:])[:10]

	type cfgField struct {
		ID       string   `json:"id"`
		Label    string   `json:"label"`
		Type     string   `json:"type"`
		Required bool     `json:"required,omitempty"`
		Shared   string   `json:"shared,omitempty"`
		Max      int      `json:"max"`
		Options  []string `json:"options,omitempty"`
	}
	type cfgForm struct {
		Code     string     `json:"code"`
		Edition  int        `json:"edition"`
		Title    string     `json:"title"`
		Optional bool       `json:"optional,omitempty"`
		Prefix   string     `json:"prefix"`
		Fields   []cfgField `json:"fields"`
	}
	// What the page needs to offer a packet, and what its own file adds.
	type cfgPacket struct {
		Code  string `json:"code"`
		Title string `json:"title"`
		Page  string `json:"page"`
	}
	type packetData struct {
		Stamp bool      `json:"stamp,omitempty"`
		Forms []cfgForm `json:"forms"`
	}
	cfg := struct {
		APIBase     string            `json:"apiBase"`
		Orders      bool              `json:"orders,omitempty"`
		Lang        string            `json:"lang"`
		Messages    map[string]string `json:"messages"`
		Packets     []cfgPacket       `json:"packets"`
		Attachments AttachmentPolicy  `json:"attachments"`
	}{APIBase: opt.APIBase, Orders: opt.Orders, Lang: opt.Lang, Messages: pageMsgs, Attachments: DefaultAttachmentPolicy}
	policy := DefaultAttachmentPolicy
	attachIntro := strings.NewReplacer("{mb}", strconv.FormatInt(policy.MaxBytes>>20, 10), "{max}", strconv.Itoa(policy.MaxCount)).Replace(m("attachIntro"))

	out := map[string][]byte{"forms.js": runtimeJS, "forms.css": runtimeCSS, "theme.js": themeJS}
	var picker strings.Builder
	for pi, p := range lib.Packets {
		if (p.Order != nil) != opt.Orders {
			continue
		}
		data := packetData{Stamp: p.Order != nil && len(p.Order.Stamps) > 0}
		fmt.Fprintf(&picker, `<li class="packet-card"><h2>%s</h2><p>%s</p><ul class="packet-forms">`, esc(p.Title), esc(p.Description))
		var toc, body strings.Builder
		for _, pf := range p.Forms {
			f := p.filingForm(lib.Forms[pf.Form])
			prefix := fmt.Sprintf("p%d-%s", pi, f.Code)
			optional := ""
			if pf.Optional {
				optional = ` <span class="muted">(` + m("optional") + `)</span>`
			}
			fmt.Fprintf(&picker, `<li><span class="code">%s</span> %s%s</li>`, esc(f.Code), esc(f.Title), optional)
			fmt.Fprintf(&toc, `<li><a href="#%s-form">%s</a>%s`, prefix, esc(f.Title), optional)
			if pf.Optional {
				fmt.Fprintf(&toc, `<label class="include"><input type="checkbox" data-include="%s"> %s</label>`, esc(f.Code), m("include"))
			}
			toc.WriteString("</li>")
			hidden := ""
			if pf.Optional {
				hidden = " hidden"
			}
			fmt.Fprintf(&body, `<section class="form" id="%s-form" data-form="%s" aria-labelledby="%s-title"%s><h2 class="form-title" id="%s-title" tabindex="-1"><span class="code">%s</span> %s</h2>`+"\n%s</section>\n",
				prefix, esc(f.Code), prefix, hidden, prefix, esc(f.Code), esc(f.Title), RenderFillable(f, prefix, msgs))
			cf := cfgForm{Code: f.Code, Edition: f.Edition, Title: f.Title, Optional: pf.Optional, Prefix: prefix}
			for _, fd := range f.AllFields() {
				if fd.CourtUse {
					continue
				}
				c := cfgField{ID: fd.ID, Label: fd.Label, Type: fd.Type, Required: fd.Required, Shared: fd.Shared, Max: fd.MaxLen()}
				for _, o := range fd.Options {
					c.Options = append(c.Options, o.Value)
				}
				cf.Fields = append(cf.Fields, c)
			}
			data.Forms = append(data.Forms, cf)
		}
		fmt.Fprintf(&picker, `</ul><a class="btn primary" href="#packet=%s">%s <span class="sr-only">%s</span></a></li>`+"\n", esc(p.Code), m("start"), esc(p.Title))
		// Attachments follow the forms: uploaded and verified one by one.
		// Orders have none; the signing statement takes their place.
		att := "attach-" + esc(p.Code)
		submitNote := ""
		if opt.Orders {
			submitNote = `<p class="hint sign-note" id="sign-note-` + esc(p.Code) + `">` + m("signNote") + `</p>`
			if len(p.Order.Stamps) > 0 {
				options := `<option value="">` + m("stampChoose") + `</option>`
				for _, s := range p.Order.Stamps {
					options += `<option value="` + esc(s) + `">` + m("stamp_"+s) + `</option>`
				}
				id := "stamp-" + esc(p.Code)
				submitNote = `<p class="stamp"><label for="` + id + `">` + m("stampLabel") + `</label> <select id="` + id + `" required>` + options + `</select></p>` + submitNote
			}
		} else {
			fmt.Fprintf(&toc, `<li><a href="#%s">%s</a></li>`, att, m("attachments"))
			fmt.Fprintf(&body, `<section class="attachments" id="%s" aria-labelledby="%s-title"><h2 class="form-title" id="%s-title" tabindex="-1">%s</h2>
<p class="hint" id="%s-hint">%s</p>
<p class="attach-add"><label for="%s-input">%s</label> <input type="file" id="%s-input" class="attach-input" accept="application/pdf,.pdf" multiple aria-describedby="%s-hint"></p>
<p class="attach-none muted">%s</p><ul class="attach-list"></ul>
<p class="sr-only attach-status" role="status" aria-live="polite"></p></section>
`, att, att, att, m("attachments"), att, attachIntro, att, m("attachAdd"), att, att, m("attachNone"))
		}
		described, keep := "", ""
		if opt.Orders {
			// Shown to those who may add to a judge's bench (ADR 0065).
			id := "keep-" + esc(p.Code)
			keep = `<div class="keep" hidden><p class="keep-for"><label for="` + id + `">` + m("keepFor") + `</label> <select id="` + id + `"></select></p><button type="button" class="btn">` + m("keep") + `</button><p class="hint keep-status" role="status"></p></div>`
			described = ` aria-describedby="sign-note-` + esc(p.Code) + `"`
		}
		dataJSON, err := scriptJSON(data)
		if err != nil {
			return nil, err
		}
		section := fmt.Sprintf(`<section class="packet" id="packet-%s" data-packet="%s" aria-labelledby="packet-%s-title" hidden>
<div class="packet-head"><a class="btn" href="#">%s</a><h1 id="packet-%s-title">%s</h1><button type="button" class="btn layout-toggle">%s</button></div>
<div class="packet-body">
<nav class="toc" aria-label="%s"><ol>%s</ol>
<div class="toc-actions">%s<button type="button" class="btn primary submit"%s>%s</button><button type="button" class="btn clear">%s</button><p class="sr-only submit-status" role="status"></p>%s</div></nav>
<div class="forms"><div class="errors" role="alert" tabindex="-1" hidden></div>
%s</div></div><script class="packet-data" type="application/json">%s</script></section>
`, esc(p.Code), esc(p.Code), esc(p.Code), m("allForms"), esc(p.Code), esc(p.Title), m("layoutSimple"), m("formsInPacket"), toc.String(), submitNote, described, m("submit"), m("clear"), keep, body.String(), dataJSON)
		sum := sha256.Sum256([]byte(section))
		name := "packet-" + p.Code + ".html"
		out[name] = []byte(section)
		cfg.Packets = append(cfg.Packets, cfgPacket{Code: p.Code, Title: p.Title, Page: name + "?v=" + hex.EncodeToString(sum[:])[:10]})
	}
	cfgText, err := scriptJSON(cfg)
	if err != nil {
		return nil, err
	}
	mark := ""
	switch opt.Logo {
	case BuiltinLogo:
		mark = brand.Logo
	case "":
	default:
		mark = `<img src="` + esc(opt.Logo) + `" alt="" width="24" height="24">`
	}
	brand := mark + `<span>OPEN x CMS</span>`
	if opt.HomeHref != "" {
		brand = `<a class="brand" href="` + esc(opt.HomeHref) + `">` + brand + `</a>`
	} else {
		brand = `<span class="brand">` + brand + `</span>`
	}
	clerk := ""
	if opt.ClerkHref != "" {
		clerk = `<a class="bar-link" href="` + esc(opt.ClerkHref) + `">` + m("clerk") + `</a>`
	}
	page := fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s · OPEN x CMS</title>
<script src="theme.js?v=%s"></script>
<link rel="stylesheet" href="forms.css?v=%s">
<script id="forms-config" type="application/json">%s</script>
<script defer src="forms.js?v=%s"></script>
</head>
<body>
<header class="bar">%s<span class="bar-title">%s</span><span class="bar-spacer"></span><button type="button" id="theme-toggle" class="btn theme-toggle" title="%s">%s</button>%s</header>
<main id="main">
<section id="picker" aria-labelledby="picker-title">
<h1 id="picker-title">%s</h1>
<p>%s</p>
<p class="fictional">%s</p>
<ul class="packets">
%s</ul>
</section>
<section id="opening" tabindex="-1" hidden>
<p role="status"></p>
<p><button type="button" class="btn primary" hidden>%s</button> <a class="btn" href="#">%s</a></p>
</section>
<div id="packets"></div>
<section id="receipt" class="receipt" aria-labelledby="receipt-title" tabindex="-1" hidden>
<h1 id="receipt-title">%s</h1>
<p>%s</p>
<dl><dt>%s</dt><dd class="receipt-number"></dd><dt>%s</dt><dd class="receipt-title"></dd><dt>%s</dt><dd><ul class="receipt-forms"></ul></dd><dt class="receipt-attachments-label">%s</dt><dd class="receipt-attachments-list"><ul class="receipt-attachments"></ul></dd></dl>
<a class="btn primary" href="#">%s</a>
</section>
</main>
<dialog id="field-help" aria-labelledby="field-help-title" aria-describedby="field-help-text">
<h2 id="field-help-title"></h2>
<p id="field-help-text"></p>
<form method="dialog"><button class="btn" autofocus>%s</button></form>
</dialog>
</body>
</html>
`, esc(opt.Lang), m("pageTitle"), ver, ver, cfgText, ver, brand, m("pageTitle"), m("themeToggle"), m("themeLight"), clerk,
		m("heading"), m("intro"), m("fictional"), picker.String(), m("packetRetry"), m("allForms"),
		m("filed"), m("receiptIntro"), m("receipt"), m("filingTitle"), m("formsFiled"), m("attachments"), m("fileMore"), m("helpClose"))
	out["index.html"] = []byte(page)
	return out, nil
}

// scriptJSON is v as JSON that is safe inside a script element.
func scriptJSON(v any) (string, error) {
	data, err := json.Marshal(v) // writes <, >, and & as escapes
	return string(data), err
}
