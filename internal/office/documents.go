package office

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"openxcms/internal/objstore"
)

func send(w http.ResponseWriter, f file) {
	h := w.Header()
	h.Set("Content-Type", f.mediaType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	_, _ = w.Write(f.data)
}

// fileName keeps a name safe to save under: no path, no control characters.
func fileName(s string) string {
	s = filepath.Base(strings.ReplaceAll(strings.TrimSpace(s), `\`, "/"))
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || strings.ContainsRune(`"<>:|?*/`, r) {
			return '_'
		}
		return r
	}, s)
	if s == "" || s == "." || s == ".." {
		s = "document"
	}
	if r := []rune(s); len(r) > 150 {
		ext := filepath.Ext(s)
		if len(ext) > 12 {
			ext = ""
		}
		s = string(r[:130]) + ext
	}
	return s
}

// addVersion stores bytes as a document's next version.
func (s *Server) addVersion(q *request, doc, name, mediaType string, data []byte) (int, error) {
	ref, err := s.cfg.Files(q.me.OfficeID).Put(q, data)
	if err != nil {
		return 0, err
	}
	var v int
	if err := q.tx.QueryRow(q, `UPDATE office_document SET version = version + 1, revision = revision + 1, updated_at = now(), updated_by = $2 WHERE record_id = $1 RETURNING version`, doc, q.me.UserID).Scan(&v); err != nil {
		return 0, err
	}
	_, err = q.tx.Exec(q, `INSERT INTO office_document_version (document, version, file_name, media_type, byte_size, sha256, storage_ref, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		doc, v, fileName(name), mediaType, len(data), ref.Digest(), string(ref), q.me.UserID)
	return v, err
}

// handleUpload adds a file, or a new version of it, to a document.
func (s *Server) handleUpload(q *request) (any, error) {
	k := q.kindOf("document")
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	if s.cfg.NoUploads {
		return nil, problem{http.StatusForbidden, "noUploads", ""}
	}
	if !q.me.may(k.Write) {
		return nil, errRole
	}
	doc, err := q.get(k, id)
	if err != nil {
		return nil, err
	}
	if doc["status"] == "final" {
		return nil, bad("finalLocked", "")
	}
	mt, _, err := mime.ParseMediaType(q.r.Header.Get("Content-Type"))
	if err != nil {
		mt = "application/octet-stream"
	}
	data, err := io.ReadAll(io.LimitReader(q.r.Body, MaxFile+1))
	if err != nil {
		return nil, problem{http.StatusBadRequest, "badRequest", ""}
	}
	if len(data) > MaxFile {
		return nil, problem{http.StatusRequestEntityTooLarge, "tooLarge", ""}
	}
	if len(data) == 0 {
		return nil, bad("emptyFile", "")
	}
	request := q.r.URL.Query().Get("requestId")
	done, _, _, err := q.once(request, data)
	if err != nil {
		return nil, err
	}
	if !done {
		if _, err := s.addVersion(q, id, q.r.URL.Query().Get("name"), mt, data); err != nil {
			return nil, err
		}
		if err := q.log(act{action: "addFile", kind: "document", id: id, matter: str(doc["matterId"]), requestID: request, content: data}); err != nil {
			return nil, err
		}
	}
	doc, err = q.get(k, id)
	return map[string]any{"record": doc}, err
}

func (s *Server) load(q *request, doc string, version any) (file, error) {
	var f file
	var ref string
	rows, err := q.tx.Query(q, `SELECT file_name, media_type, storage_ref FROM office_document_version WHERE document = $1 AND ($2::integer IS NULL OR version = $2) ORDER BY version DESC LIMIT 1`, doc, version)
	if err != nil {
		return f, err
	}
	ok := rows.Next()
	if ok {
		err = rows.Scan(&f.name, &f.mediaType, &ref)
	}
	rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return f, err
	}
	if !ok {
		return f, errMissing
	}
	f.data, err = s.cfg.Files(q.me.OfficeID).Get(q, objstore.Ref(ref))
	return f, err
}

func (s *Server) handleDownload(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	doc, err := q.get(q.kindOf("document"), id)
	if err != nil {
		return nil, err
	}
	if doc["protected"] == true && !q.me.may(victims) {
		return nil, errRole
	}
	var version any
	if v := q.r.URL.Query().Get("version"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return nil, errMissing
		}
		version = n
	}
	f, err := s.load(q, id, version)
	if err != nil {
		return nil, err
	}
	return f, q.log(act{action: "download", kind: "document", id: id, matter: str(doc["matterId"])})
}

// handleCustody adds a link to a piece of evidence's chain of custody.
func (s *Server) handleCustody(q *request) (any, error) {
	k := q.kindOf("evidence")
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	if !q.me.may(k.Write) {
		return nil, errRole
	}
	ev, err := q.get(k, id)
	if err != nil {
		return nil, err
	}
	var in struct {
		RequestID string         `json:"requestId"`
		Values    map[string]any `json:"values"`
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	done, _, _, err := q.once(in.RequestID, raw)
	if err != nil || done {
		return map[string]any{"record": ev}, err
	}
	v, err := q.values(custody, in.Values, "", true)
	if err != nil {
		return nil, err
	}
	if v["happenedAt"].(time.Time).After(s.cfg.Now().Add(time.Minute)) {
		return nil, bad("future", "happenedAt")
	}
	if _, err := q.tx.Exec(q, `INSERT INTO office_custody (evidence, action, from_whom, to_whom, location, note, happened_at, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, v["action"], v["fromWhom"], v["toWhom"], v["location"], v["note"], v["happenedAt"], q.me.UserID); err != nil {
		return nil, err
	}
	if v["location"] != nil {
		if _, err := q.tx.Exec(q, `UPDATE office_evidence SET location = $2, revision = revision + 1, updated_at = now(), updated_by = $3 WHERE record_id = $1`, id, v["location"], q.me.UserID); err != nil {
			return nil, err
		}
	}
	if err := q.log(act{action: "custody", kind: "evidence", id: id, matter: str(ev["matterId"]), requestID: in.RequestID, content: raw}); err != nil {
		return nil, err
	}
	ev, err = q.get(k, id)
	return map[string]any{"record": ev}, err
}

// custody is what a custody entry holds. It has no revision: it is only
// ever added to.
var custody = &Kind{Name: "custody", Table: "office_custody", Fields: []Field{
	pick("action", "collected received checkedOut checkedIn transferred tested copied returned destroyed").must(),
	line("fromWhom").must(), line("toWhom").must(), line("location"), text("note"), of("happenedAt", "instant").must()}}

// ------------------------------------------------------------- productions

// producible checks an item before it joins a production: one document or
// one piece of evidence, not work product, not withheld, and the
// production not yet sent.
func (q *request) producible(vals record) error {
	doc, ev := vals["document"], vals["evidence"]
	if (doc == nil) == (ev == nil) {
		return bad("oneItem", "document")
	}
	var status string
	if err := q.tx.QueryRow(q, `SELECT status FROM office_production WHERE record_id = $1 FOR UPDATE`, vals["production"]).Scan(&status); err != nil {
		return err
	}
	if status != "preparing" && status != "received" {
		return bad("alreadySent", "production")
	}
	if doc != nil {
		if held, err := q.exists(`SELECT 1 FROM office_document WHERE record_id = $1 AND (work_product OR discoverable = 'no')`, doc); err != nil {
			return err
		} else if held && status == "preparing" {
			return bad("withheld", "document")
		}
	} else if held, err := q.exists(`SELECT 1 FROM office_evidence WHERE record_id = $1 AND discoverable = 'no'`, ev); err != nil {
		return err
	} else if held {
		return bad("withheld", "evidence")
	}
	if dup, err := q.exists(`SELECT 1 FROM office_production_item WHERE production = $1 AND removed_at IS NULL AND (document = $2 OR evidence = $3)`, vals["production"], doc, ev); err != nil {
		return err
	} else if dup {
		return problem{http.StatusConflict, "alreadyExists", "document"}
	}
	return nil
}

// handleSend fixes what was produced: every item gets its number, every
// document the version and digest sent. After this nothing in the
// production changes.
func (s *Server) handleSend(q *request) (any, error) {
	k := q.kindOf("production")
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	if !q.me.may(attorneys) {
		return nil, errRole
	}
	var in struct {
		RequestID string `json:"requestId"`
		Revision  int    `json:"revision"`
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	p, err := q.get(k, id)
	if err != nil {
		return nil, err
	}
	done, _, _, err := q.once(in.RequestID, raw)
	if err != nil {
		return nil, err
	}
	if done {
		return map[string]any{"record": p}, nil
	}
	if p["status"] != "preparing" {
		return nil, bad("alreadySent", "")
	}
	if p["contact"] == nil {
		return nil, bad("required", "contact")
	}
	matter := str(p["matterId"])
	var number string
	// The lock on the matter keeps two productions from taking one number.
	if err := q.tx.QueryRow(q, `SELECT number FROM office_matter WHERE record_id = $1 FOR UPDATE`, matter).Scan(&number); err != nil {
		return nil, err
	}
	items, err := q.rows(`SELECT to_jsonb(i) || jsonb_build_object('held', COALESCE(d.work_product OR d.discoverable = 'no' OR d.removed_at IS NOT NULL, e.discoverable = 'no' OR e.removed_at IS NOT NULL),
			'latest', d.version, 'digest', v.sha256)
		FROM office_production_item i LEFT JOIN office_document d ON d.record_id = i.document LEFT JOIN office_evidence e ON e.record_id = i.evidence
		LEFT JOIN office_document_version v ON v.document = d.record_id AND v.version = d.version
		WHERE i.production = $1 AND i.removed_at IS NULL ORDER BY i.created_at, i.record_id`, id)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, bad("nothingToSend", "")
	}
	var last int
	if err := q.tx.QueryRow(q, `SELECT COALESCE(max(right(control_number, 6)::integer), 0) FROM office_production_item WHERE matter_id = $1`, matter).Scan(&last); err != nil {
		return nil, err
	}
	for i, it := range items {
		if it["held"] == true {
			return nil, bad("withheld", "")
		}
		if it["document"] != nil && it["digest"] == nil {
			return nil, bad("noFile", "")
		}
		var version, digest any
		if it["document"] != nil {
			version, digest = str(it["latest"]), it["digest"]
		}
		if _, err := q.tx.Exec(q, `UPDATE office_production_item SET control_number = $2, version = $3::text::integer, sha256 = $4, revision = revision + 1, updated_at = now(), updated_by = $5 WHERE record_id = $1`,
			it["recordId"], fmt.Sprintf("%s-%06d", number, last+i+1), version, digest, q.me.UserID); err != nil {
			return nil, err
		}
	}
	if str(p["revision"]) != strconv.Itoa(in.Revision) {
		return nil, errStale
	}
	if err := q.update(k, p, record{"status": "sent", "sentOn": s.today().String()}, act{requestID: in.RequestID, content: raw}); err != nil {
		return nil, err
	}
	p, err = q.get(k, id)
	return map[string]any{"record": p}, err
}

// cell keeps a spreadsheet from running a value as a formula.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// handlePackage is a sent production as one ZIP file: an index, and each
// document as it was sent.
func (s *Server) handlePackage(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	p, err := q.get(q.kindOf("production"), id)
	if err != nil {
		return nil, err
	}
	if p["sentOn"] == nil {
		return nil, bad("notSent", "")
	}
	items, err := q.rows(`SELECT to_jsonb(i) || jsonb_build_object('title', COALESCE(d.title, e.tag || ' ' || e.description), 'what', COALESCE(d.kind, e.kind))
		FROM office_production_item i LEFT JOIN office_document d ON d.record_id = i.document LEFT JOIN office_evidence e ON e.record_id = i.evidence
		WHERE i.production = $1 AND i.removed_at IS NULL ORDER BY i.control_number`, id)
	if err != nil {
		return nil, err
	}
	// ponytail: the whole package is built in memory. Stream it when offices
	// produce more than a few hundred megabytes at a time.
	var buf, index bytes.Buffer
	z := zip.NewWriter(&buf)
	c := csv.NewWriter(&index)
	_ = c.Write([]string{"number", "type", "title", "file", "sha256"})
	for _, it := range items {
		num, name := str(it["controlNumber"]), ""
		if it["document"] != nil {
			f, err := s.load(q, str(it["document"]), str(it["version"]))
			if err != nil {
				return nil, err
			}
			name = num + "_" + f.name
			w, err := z.Create(name)
			if err != nil {
				return nil, err
			}
			if _, err := w.Write(f.data); err != nil {
				return nil, err
			}
		}
		_ = c.Write([]string{num, str(it["what"]), cell(str(it["title"])), cell(name), str(it["sha256"])})
	}
	c.Flush()
	w, err := z.Create("index.csv")
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(index.Bytes()); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return file{fileName("production-"+str(p["title"])) + ".zip", "application/zip", buf.Bytes()}, q.log(act{action: "download", kind: "production", id: id, matter: str(p["matterId"])})
}

// -------------------------------------------------------- document drafting

var mergeField = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

const blank = "________"

// merge fills a template's fields. A field with no value leaves a blank
// line to fill in; one the service does not know is an error.
func merge(body string, vals map[string]string) (string, error) {
	var unknown string
	out := mergeField.ReplaceAllStringFunc(body, func(m string) string {
		name := mergeField.FindStringSubmatch(m)[1]
		v, ok := vals[name]
		if !ok {
			if unknown == "" {
				unknown = name
			}
			return m
		}
		if v == "" {
			return blank
		}
		return v
	})
	if unknown != "" {
		return "", bad("unknownField", unknown)
	}
	return out, nil
}

// docx is a plain word processor document: a line is a paragraph, and one
// that starts with "# " a heading.
func docx(body string) ([]byte, error) {
	var doc bytes.Buffer
	doc.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, l := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		prop, run := "", ""
		if h, ok := strings.CutPrefix(l, "# "); ok {
			l, prop, run = h, `<w:pPr><w:jc w:val="center"/></w:pPr>`, `<w:rPr><w:b/></w:rPr>`
		}
		doc.WriteString(`<w:p>` + prop + `<w:r>` + run + `<w:t xml:space="preserve">`)
		if err := xml.EscapeText(&doc, []byte(l)); err != nil {
			return nil, err
		}
		doc.WriteString(`</w:t></w:r></w:p>`)
	}
	doc.WriteString(`<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr></w:body></w:document>`)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, p := range [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", doc.String()},
	} {
		w, err := z.Create(p[0])
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, p[1]); err != nil {
			return nil, err
		}
	}
	err := z.Close() // writes the ZIP's directory, so before the bytes are read
	return buf.Bytes(), err
}

const docxType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

type generate struct {
	RequestID  string            `json:"requestId"`
	TemplateID string            `json:"templateId"`
	MatterIDs  []string          `json:"matterIds"`
	ContactIDs []string          `json:"contactIds"`
	Role       string            `json:"role"`    // or everyone in this role
	Answers    map[string]string `json:"answers"` // {{ask.…}}
	Paper      string            `json:"paper"`   // also track serving it: a paper's kind
}

// handleGenerate drafts a template for each matter named, and for each
// person chosen in it, and files the drafts in the matters.
func (s *Server) handleGenerate(q *request) (any, error) {
	k := q.kindOf("document")
	if !q.me.may(k.Write) {
		return nil, errRole
	}
	var in generate
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	if len(in.MatterIDs) == 0 || len(in.MatterIDs) > 200 {
		return nil, bad("required", "matterIds")
	}
	if f := q.kindOf("participant").field("role"); in.Role != "" && !slices.Contains(f.Options, in.Role) {
		return nil, bad("invalid", "role")
	}
	t, err := q.get(q.kindOf("template"), in.TemplateID)
	if errors.Is(err, errMissing) {
		return nil, bad("invalid", "templateId")
	}
	if err != nil {
		return nil, err
	}
	done, _, _, err := q.once(in.RequestID, raw)
	if err != nil || done {
		return map[string]any{"made": 0}, err
	}
	if err := q.log(act{action: "generate", kind: "template", id: str(t["recordId"]), requestID: in.RequestID, content: raw}); err != nil {
		return nil, err
	}
	made := 0
	for _, id := range in.MatterIDs {
		if err := q.matter(id); err != nil {
			return nil, err
		}
		n, err := s.draft(q, t, id, in)
		if err != nil {
			return nil, err
		}
		made += n
	}
	if made == 0 {
		return nil, bad("nobody", "role")
	}
	return map[string]any{"made": made}, nil
}

func (s *Server) draft(q *request, t record, id string, in generate) (int, error) {
	m, err := q.get(q.kindOf("matter"), id)
	if err != nil {
		return 0, err
	}
	vals := map[string]string{"office.name": q.me.Office, "me.name": q.me.Name, "today": s.today().String(),
		"court.number": "", "court.caption": "", "charges": "", "contact.name": "", "contact.address": "", "contact.email": "", "contact.phone": "", "contact.organization": ""}
	for _, f := range q.kindOf("matter").Fields {
		if f.Type != "member" && f.Type != "contact" && f.Type != "courtCase" && f.Type != "boolean" {
			vals["matter."+f.Name] = str(m[f.Name])
		}
	}
	for name, v := range in.Answers {
		vals["ask."+name] = strings.TrimSpace(v)
	}
	if c := str(m["courtCaseId"]); c != "" {
		head, err := s.courtCase(q, c)
		if err != nil {
			return 0, err
		}
		if head != nil && head.Level != "sealed" {
			vals["court.number"], vals["court.caption"] = head.Number, head.Caption
		}
	}
	people, err := q.rows(`SELECT to_jsonb(c) || jsonb_build_object('role', p.role) FROM office_participant p JOIN office_contact c ON c.record_id = p.contact WHERE p.matter_id = $1 AND p.removed_at IS NULL ORDER BY p.created_at`, id)
	if err != nil {
		return 0, err
	}
	byRole := map[string][]string{}
	for _, p := range people {
		name := str(p["name"])
		if p["protected"] == true { // by a pseudonym, unless the paper is to them
			if name = str(p["pseudonym"]); name == "" {
				name = "Protected person"
			}
		}
		byRole[str(p["role"])] = append(byRole[str(p["role"])], name)
	}
	for _, r := range q.kindOf("participant").field("role").Options {
		vals["people."+r] = strings.Join(byRole[r], ", ")
	}
	charges, err := q.rows(`SELECT to_jsonb(c) FROM office_charge c WHERE matter_id = $1 AND removed_at IS NULL AND decision NOT IN ('declined', 'held') ORDER BY count_number NULLS LAST, created_at`, id)
	if err != nil {
		return 0, err
	}
	var counts []string
	for i, c := range charges {
		words, err := merge(str(c["language"]), vals) // an offense's language has fields too
		if err != nil {
			return 0, err
		}
		counts = append(counts, strings.TrimSpace(fmt.Sprintf("%d. %s, %s (%s)\n%s", i+1, str(c["statute"]), str(c["description"]), str(c["level"]), words)))
	}
	vals["charges"] = strings.Join(counts, "\n")
	if q.me.Type == Supervision {
		if err := s.reportFields(q, id, vals); err != nil {
			return 0, err
		}
	}

	type to struct {
		id, name  string
		protected bool
	}
	targets := []to{}
	for _, p := range people {
		if pid := str(p["recordId"]); slices.Contains(in.ContactIDs, pid) || (in.Role != "" && p["role"] == in.Role) {
			if p["protected"] == true && !q.me.may(victims) {
				return 0, errRole
			}
			if !slices.ContainsFunc(targets, func(t to) bool { return t.id == pid }) {
				name := str(p["name"])
				if p["protected"] == true { // the draft's title, which everyone reads
					var err error
					if name, err = q.pseudonym(pid); err != nil {
						return 0, err
					}
				}
				targets = append(targets, to{pid, name, p["protected"] == true})
			}
		}
	}
	if len(targets) == 0 {
		if in.Role != "" {
			return 0, nil // a batch skips a matter with nobody in the role
		}
		if len(in.ContactIDs) > 0 {
			return 0, bad("invalid", "contactIds")
		}
		targets = append(targets, to{})
	}
	for _, c := range targets {
		title := str(t["name"])
		if c.id != "" {
			title += ": " + c.name
			for _, p := range people {
				if str(p["recordId"]) == c.id {
					for _, f := range []string{"name", "address", "email", "phone", "organization"} {
						vals["contact."+f] = str(p[f])
					}
				}
			}
		}
		body, err := merge(str(t["body"]), vals)
		if err != nil {
			return 0, err
		}
		data, err := docx(body)
		if err != nil {
			return 0, err
		}
		doc, _, err := s.create(q, q.kindOf("document"), id, map[string]any{"title": title, "kind": t["kind"], "source": "Drafted from a template", "protected": c.protected}, act{})
		if err != nil {
			return 0, err
		}
		if _, err := s.addVersion(q, doc, title+".docx", docxType, data); err != nil {
			return 0, err
		}
		if in.Paper != "" && c.id != "" {
			if _, _, err := s.create(q, q.kindOf("paper"), id, map[string]any{"title": title, "kind": in.Paper, "contact": c.id}, act{}); err != nil {
				return 0, err
			}
		}
	}
	return len(targets), nil
}
