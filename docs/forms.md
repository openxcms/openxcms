# Court forms and packets

Court forms are defined in YAML and drawn in SVG ([ADR 0006](adr/0006-svg-court-forms.md)). One definition gives three things:

- the **fillable form**: SVG pages in the browser with native HTML controls placed over the layout, and the same form as a [simple layout](adr/0061-accessible-forms.md) of one column;
- the **filed document**: the filer's answers, stored as a `.form` document and drawn as the completed SVG form (see [Completed forms](#completed-forms-form-documents));
- the **issued document**: for forms the court completes or generates, such as a summons, a citation, or an order, the pages drawn with the filing's answers and the court's values.

`internal/forms` holds the format, layout, rendering, checks, and issuing. `cmd/formgen` generates the filing page. The definitions in `definitions/forms` are of two kinds, and each page's footer says which:

- **Fictional test forms** of the fictional Superior Court of Riverbend County (`GC-PETITION`, `CV-SUMMONS`, and the others without a state prefix).
- **Demo renditions of official forms** from the [legal forms research collection](research/legal-forms/README.md): 118 California and Washington forms, coded as in the collection (`CA-GC-310`, `WA-GDN-R-201`), edition 1 ([ADR 0034](adr/0034-demo-renditions-of-official-court-forms.md)). Each holds the legal facts OPEN x CMS tracks for its form, not the whole official layout, and names a fictional county court. Its footer says it is not the official form and where to get that. The collection's fictional completed example of each form (`docs/research/legal-forms/examples/<area>/<code>.form`) is a `.form` document of its definition. Packets `7*.packet.yaml` group them by use case, and `8*-order.packet.yaml` are the orders the judge signs.

A court's real forms belong in its state's configuration pack ([ADR 0010](adr/0010-state-configuration-packs.md)).

## Forms

A `*.form.yaml` file ([schema](../schemas/court-form.v4.schema.json); versions [1](../schemas/court-form.v1.schema.json), [2](../schemas/court-form.v2.schema.json), and [3](../schemas/court-form.v3.schema.json) are still read) defines one edition of a form.

| Key | Meaning |
| --- | --- |
| `code`, `edition`, `revised` | The form's identity. A filing names the edition it was filled on; an edition that is no longer defined is refused. |
| `title`, `court`, `notice`, `intro` | Printed text. `notice` goes in every page's footer. |
| `issuer` | `filer` (the default) or `court`. A court form, such as an order, is never filled by a filer; the court issues it. |
| `caption` | `style: matter` (one party, "In the matter of …") or `versus` (two parties), the party fields, and `caseNumber: filer` (the filer writes it) or `court` (the court assigns it). |
| `sections` | Numbered sections, each with a `heading`, optional paragraphs of `text`, and `fields`. |
| `confidential` | Version 2 and later: the filed form is a restricted document. |
| `checks` | Version 3: rules across money answers, each `{ id, message, add, subtract, equals }`. The sum of `add` minus the sum of `subtract` must equal `equals`, computed in whole cents; an empty answer counts as zero. A filing that breaks one is refused with the `message`, on the `equals` field. The conservator's account uses one so that it balances (GC-22). |

A field has an `id`, a `label`, and a `type`: `text`, `textarea`, `date`, `number`, `money`, `email`, `tel`, `choice` (radio buttons), `checks` (check boxes), or `check` (one box). Version 4 also requires `help` on each field. Explain what belongs in the field and how it relates to this form. The browser shows that text in a dialog opened from the field’s information button. Case number help comes from the shared form messages. Include translations in the catalog passed to `formgen -catalog`.

Optional keys:

- `required`;
- `width`: `full`, `half`, or `third`; fields flow into rows;
- `lines`: the height of a textarea;
- `options`: `{ value, label }` for `choice` and `checks`;
- `hint`: help text under the field;
- `max`: a length limit (default 200, or 4,000 for a textarea);
- `courtUse`: the clerk or judge completes it. The filer sees a shaded box. A court-use field is never required of the filer;
- `shared`: a dotted key, such as `respondent.name`. See below.

Layout is computed in Go in points on US Letter pages, with Helvetica metrics plus a margin for the fonts browsers substitute. A long answer to a textarea continues on the next page under "(continued)", and every page is numbered "Page n of m".

## Packets

A `*.packet.yaml` file ([schema](../schemas/form-packet.v9.schema.json)) lists forms that are filed together as one filing. The library also reads packet versions 1 through 8.

Packet version 9 adds the optional `order.stamps`: the rulings a judge chooses from when signing, of `granted`, `granted_in_part`, and `denied`. The choice is then required, and the stamp is part of the signed document and of its title. The [example order on a motion](../definitions/forms/6-ruling-order.packet.yaml) uses it.

Packet version 8 adds the optional `order.waiver` mapping. It names the signed decision, applicant and limit fields and the payer key for covered fees. The [example order](../definitions/forms/6-fw-order.packet.yaml) uses the rule in [ADR 0043](adr/0043-payment-and-waiver-authority.md).

Packet version 7 adds two optional checks to `files`. The processor uses `eventsByState` to select an event for the locked case state, falling back to `event`. Each key in `matchOpening` must name a required shared text answer. It must match a nonempty answer in the accepted opening forms after folding case and collapsing whitespace. The original documents stay unchanged. See [ADR 0038](adr/0038-filing-acceptance-and-case-ordering.md).

The processor supplies `input.filing.openingIssuedOn` when the opening filing has an issuance timestamp. It uses the court’s local date. Issuance calculates hearing and report dates only for documents that use them.

| Key | Meaning |
| --- | --- |
| `forms` | The forms in order; `optional: true` lets the filer leave one out (an "Include this form" box). |
| `caption` | The filing's caption, from shared keys, such as `Guardianship of {respondent.name}`. |
| `filer` | The shared key that names the filer. |
| `queue` | The work queue the filing goes to, such as `intake`. |
| `caseNumberPrefix` | Starts the case number assigned when the court first issues documents, such as `GC`. |
| `issues` | The documents the court generates from the filing: `{ form }`, or `{ form, when }` to issue it only when the filer included the form named in `when` (an order on a fee waiver request). |
| `existingCase` | Version 2 and later: the filing goes into a case that is already open, named by the filer's case number, instead of opening one. |
| `caseType`, `practice` | Version 3, required to open a case: the type of the case that accepting the filing opens, and its practice area (`guardianship_conservatorship`, `probate`, `family`, `civil`, or `criminal`). |
| `reviewBeforeAccept` | Version 3: an examiner must recommend approval before the clerk can accept the filing. See below. |
| `parties` | Version 3, required to open a case: its participants, each `{ role, name }` where `name` is the shared key of a text answer, such as `{ role: Respondent (protected person), name: respondent.name }`. A participant whose answer is empty is not recorded. |
| `opens` | Version 4: how accepting the filing opens its case on the write path ([ADR 0024](adr/0024-gateway-and-filing-intake-on-the-write-path.md)). `caseType` is the case type definition's code and `event` its creating event; `fields` are the event's input fields, each `{ field, shared }` with a `currency` for a money answer; `participants` are `{ id, role, name }`: the case's key for the participant, a participant role of the case type, and the shared key of a text answer. A packet without it cannot be accepted on the write path. |
| `opens.select` | Version 6. A required shared checks field selects a case type, title, and participant role overrides. The packet lists every nonempty combination of options. Selection order has no effect. Issuance reserves the number in the selected series and acceptance runs the opening event under that case type. |
| `requireAssignedJudge` | Version 6. When true, issuance waits for the clerk to assign the presiding judge. The default permits issuance while the assignment is pending. |
| `files` | Version 4, for an `existingCase` packet: how accepting it records it in the open case ([ADR 0025](adr/0025-filing-into-open-cases-review-issue-docket-hearing.md)): `event` is an event of the case's case type, and `fields` its input fields from shared answers, as in `opens`. |

**Shared keys.** Fields with the same `shared` key are one answer. Typing the respondent's name on the petition fills it on the citation. Their types and options must match across the packet and its issued forms. The server refuses a filing whose shared answers differ. In `opens.fields` and `files.fields`, a mapped `checks` answer reaches the event as a list of option codes. For example, the proof of service guard checks for both `summons` and `complaint` regardless of selection order. Captions and party names still use only scalar answers.

### Civil and Criminal examples

These fictional examples exercise the shared filing path in development. The [pilot scope](pilot-scope.md) is unchanged. Use fictional data only. The [example publication policy](../definitions/public-policy.yaml) includes both practice areas.

| Walkthrough | Opening packets | Follow-up filings |
| --- | --- | --- |
| [Civil complaint and response](use-cases/05-civil-lawsuit-to-default.md) | `CV-COMPLAINT-PACKET` and `CA-CV-PI-PACKET` both open `CV-GENERAL` | Proof of personal service, answer, request for default or dismissal |
| [Criminal complaint and plea form](use-cases/11-criminal-complaint-and-plea.md) | `CR-COMPLAINT-PACKET` opens `CR-FELONY` | A plea form for judicial review on count 1 |

Run the scenarios locally without a database.

```sh
OPENXCMS_ENV=DEV go run ./cmd/defsim definitions/examples/civil-general.v1.scenario.yaml definitions/examples/criminal-felony.v1.scenario.yaml
```

For the [development deployment](dev-server.md#openxcmsorg), `scripts/publish-dev-case-types.sh` publishes these definitions along with the guardianship examples through the API. The example calendar starts in 2027. The standalone in-memory server can demonstrate submitting and docketing the forms. The processor applies the rules and tracks deadlines. A clerk must check the parties and supporting documents before acceptance.

Three further fictional case types go beyond the demos, as case events and orders rather than packets: `CV-MULTI` (several defendants, a judgment with several debtors, payment, discharge and writs), `CR-FELONY-COUNTS` (counts, amendments, pleas, dispositions and sentences) and `TR-CITATION` (an infraction paid without appearing, or taken to a hearing). Their scenarios run with the same command. The filing packets cannot yet repeat a party or a count, so opening them from a form is the next step ([roadmap](roadmap.md#expansion-areas)).

The workspace shows intake filings and the resulting case state, docket and deadlines. The example definitions also create review tasks on the court record. The workspace does not yet list these tasks in separate review queues.

## Filing

The filing page shows each packet's forms in order, with a table of contents, Submit, and Clear. Answers are kept as a draft in the browser until the packet is filed. A draft outlasts a session that ran out, and returns when the same person signs in again in that tab. There is no signature step: Submit files the packet.

Submit sends one command:

```json
{ "type": "filing.submit", "requestId": "…", "input": {
  "packet": "GC-PETITION-PACKET", "lang": "en",
  "forms": [ { "code": "GC-PETITION", "edition": 2, "values": { "respondent_name": "…", "appointment_type": ["guardian_person"] } } ] } }
```

Values are strings, or lists of option values for `checks`. A filing with attachments also carries `"attachments": [{ "upload": "…", "sha256": "…", "title": "Physician's declaration" }]` ([command schema 1.5](../schemas/command.v1.5.schema.json)). The browser checks answers first and lists any problems with links to the fields. The server checks again (`Library.Check`): packet membership, editions, required forms and answers, types, options, lengths, printable text, court-use fields left empty, and shared answers that agree. A rejection's reason goes back to the page. A retry reuses the request ID, so a filing is never made twice. The committed outcome carries the `receipt` and the `filing` caption ([command API 1.16](../schemas/commands.openapi.yaml)).

### Attachments

Each packet ends with **Attachments**: a native file input (**Add PDF files**) and a list of the files added ([ADR 0020](adr/0020-filing-attachments-and-form-documents.md)). The court's policy is PDF only, judged by the file's content, up to 25 MB a file and 20 a filing (`forms.DefaultAttachmentPolicy`). Each file goes through these steps:

1. **Checking:** the page checks the size and the `%PDF-` header, and computes the file's SHA-256.
2. **Uploading:** `POST /api/v1/uploads?name=…` with the bytes, with a progress bar.
3. **Verifying:** the court answers with its own SHA-256 and size.
4. **Verified:** only when both equal the page's own. Otherwise the file has **failed**, with a reason.

Each attachment has a **Description**, which starts as the file name without `.pdf` and becomes its title in the filing. **Retry** sends a failed file again. It is not offered for a file the policy refuses, such as one that is not a PDF. **Remove** takes a file out. A status line announces each verified or failed file to screen readers.

**Submit waits for every attachment.** One still uploading or verifying, one that failed, or one without a description stops the filing. The error summary names each such attachment and links to it. A draft keeps its verified attachments. When the draft comes back, the page asks the court (`GET /api/v1/uploads/{id}`) whether each one is still held.

At commit the court checks each upload again. It must still be staged (uploads expire after 24 hours), belong to the filer, be unused, and have the digest the filer verified. If any check fails, the whole filing is refused with the reason. Accepted attachments are filed as received, after the forms, and the receipt lists them.

### Completed forms (.form documents)

Each filed form, and each document the court issues, is stored as a **`.form`** document ([schema](../schemas/completed-form.v1.schema.json); media type `application/vnd.opencms.form+json`):

```json
{
  "name": "GC-PETITION",
  "version": 2,
  "values": { "respondent_name": "…", "appointment_type": ["guardian_person"] },
  "transactionId": "…"
}
```

`name` is the form's code and `version` its edition. `values` holds every non-empty answer by field id. `transactionId` is the ID of the command that created the document: the `filing.submit` for a filed form, the `filing.issue` (or `filing.accept`) for an issued one.

**Displaying a `.form` draws it:** the form's definition at that edition, filled with the values, as the completed SVG form. Every page carries **"Transaction ID: …"** in small type at its foot, below the footer rule. An edition no longer defined cannot be drawn. In code: `forms.NewCompleted`, `Completed.Bytes`, `forms.ReadCompleted`, and `Completed.Render`.

In the clerk workspace, a filing's items table links each item twice. **Document** shows it: a form drawn as SVG, or a PDF as received. **File** downloads what is stored: `GC-PETITION.form`, or the PDF.

## Issuing court documents

`Library.Issue` fills a form from, in order, the answers filed on that same form and the values of its fields' shared keys. The court supplies its own values under these keys:

| Key | Value |
| --- | --- |
| `case.number` | The case number |
| `court.today` | The date of issue |
| `court.clerk` | The clerk who issues it |
| `court.judge` | The judicial officer |
| `court.hearing_date`, `court.hearing_time`, `court.hearing_room` | The hearing |
| `court.report_due` | The first report or inventory due date |

A required field without a value stops the document from being issued, with the missing fields named. `Library.IssueAll` issues everything a packet lists under `issues`.

In the clerk workspace, **Assign presiding judge** lets the clerk designate an active officer on an opening filing or change an open case’s assignment. Issued documents name the presiding officer at issuance. The clerk can inspect the earlier document after reassignment. [Packet version 6](../schemas/form-packet.v6.schema.json) · [ADR 0035](adr/0035-petition-opening-and-judicial-assignment.md)

In the clerk workspace, **Issue documents** on a filing in the intake queue runs `filing.issue`. The development server assigns a case number, schedules a hearing three weeks out, and adds each generated document to the filing's items, where it opens as SVG. Issued orders are drafts "Generated for signature". The judge signs the order on the order page (below).

## Signing and entering orders

An order packet (packet spec 5) has an `order:` block and exactly one court-issued form, filed by `court.judge` ([ADR 0032](adr/0032-notices-service-archival-documents-and-signed-orders.md)):

```yaml
order:
  event: enter_appointment_order        # optional: the case type event entering the order runs
  fields:
    - { field: appointees, participants: [appointee] }   # the participants the order names
    - field: powers
      answer: powers                    # a checks answer on the order
      map: { finances: manage_bank_accounts, real_property: sell_real_property, residence: "", medical: "" }
```

Every option of a mapped answer must be mapped; an empty value drops it. Without an event, entering the order dockets it, and a confidential order is docketed without its title.

The page lists the packets. Each packet's forms are in a file of their own, `packet-CODE.html`, read when the packet is opened, with the settings of its fields ([ADR 0066](adr/0066-faster-reads-and-tests.md)).

`formgen -orders` generates the **order page**, which offers only order packets; the filing page never does. In the workspace, the judge's **Sign an order** opens it for the selected case. The page fills in the court's draft from `GET /api/v1/cases/{id}/order-draft`: the document issued with the case's filing, and the case number and judge. The judge completes the order, reads the signing statement, and signs. Signing sends `order.sign`, which needs a fresh sign-in. The processor:

- sets the case number, judge, and date itself;
- stamps the signature ("/s/ Name", date and time) below the last section;
- stores the `.form` document and its PDF/A archival rendition.

The clerk's **Enter order** then runs the event with the order's answers as input.

## Archival copies (PDF/A)

`internal/pdfa` writes PDF/A-2b from the SVG that `internal/forms` draws, tagged for screen readers from the SVG's roles ([ADR 0061](adr/0061-accessible-forms.md)). It embeds subset DejaVu fonts with a ToUnicode map and an sRGB output intent. Each page group becomes a page, and the output is deterministic. Overflowing text is paginated by the Go layout before drawing, so the PDF has the same pages as the SVG. Every issued document and signed order gets an archival `document_version` (`rendition = 'archival'`, `source_version_id`). `GET /api/v1/cases/{id}/documents/{doc}` serves a case document: a `.form` as SVG, or a rendition as PDF.

## Accepting or returning a filing

**Accept** (`filing.accept`, Ctrl+Enter) issues any outstanding documents, then the [processor](../internal/casework/accept.go) runs the packet's opening or filing event. The pinned definition determines which documents each docket entry links. For example, a single entry links the civil complaint packet and the issued summons. If the event fails, the transaction rolls back and the filing remains in intake. **Return** (`filing.return`) needs a reason, which is sent to the filer. Both successful commands remove the filing from its queue.

A packet with `reviewBeforeAccept`, such as the conservator's account, waits for an examiner first (GC-23). The [review handler](../internal/intake/work.go) checks the examiner role. **Recommend approval** (`review.recommend`) records the examiner's findings. **Ask the filer** (`review.question`) sends the filer questions, and the review stays open. Acceptance requires a recommendation.

### Known gaps

- **The account is not confidential.** GC-25 requires the protected person's financial details to be restricted while the docket entry stays public, but `GC-ACCOUNT` is not marked `confidential`. In the development server only the assigned clerk (Rosa) and the filer may see restricted documents. A confidential account would therefore be hidden from the examiner who must review it. Fixing this needs an access rule that lets the reviewer of a queue see the restricted filings routed to it.
- **Deadline follow-up.** The processor computes deadlines through `internal/calendar`. Staff still mark a deadline met separately after checking a filing. Automated reminders and overdue escalation to an order to show cause remain future work.
- **No continuity check between accounts.** GC-22 requires each account to continue the prior period: its beginning balance equals the last settled ending balance, and its period starts the day after. Only the balance within one account is checked.
- **Examiner review.** The findings remain on the filing. A separate review document and `OversightReport` record remain future work (GC-23).
- **Packet coverage.** The [standalone development server](dev-server.md) simulates acceptance for more packets. On the write path, opening a case requires an `opens` mapping and a published definition. A follow-up packet needs a `files` event that the case's pinned version allows.

## Generating

```sh
go run ./cmd/formgen -check                                      # validate the definitions
go run ./cmd/formgen -out web/dist/clerk/forms -api-base /workspace # the filing page
go run ./cmd/formgen -document GC-PETITION > petition.svg         # a blank form as SVG
go run ./cmd/formgen -document GC-ORDER -values order.json > order.svg
go run ./cmd/formgen -show petition.form > petition.svg          # draw a completed .form document
go run ./cmd/formgen -extract > forms-catalog.json               # every translatable string
go run ./cmd/formgen -catalog es.json -lang es -out …            # a translated page
```

`-values` reads a JSON object keyed by field id (`appointee_name`) or shared key (`respondent.name`, `court.today`).

## Tests

- `internal/forms` (`completed_test.go`): a `.form` conforms to its schema, reads back the same, and draws with its transaction ID on every page; malformed `.form` documents and undefined editions are refused; the transaction ID is escaped; attachment references are checked (digest, duplicates, descriptions, count); content sniffing; the page offers attachments with the policy.
- `internal/devserver` (`uploads_test.go`): uploads refused when anonymous, empty, not PDF, or too large; names are cleaned; another user cannot see an upload. A filing is refused for a wrong digest, an unknown, used, or another user's upload, or a missing description. A filed attachment is served as received, inline and as a download. The petition's `.form` matches its schema and names the filing's transaction, and its SVG shows it on every page. Issued documents name the issuing transaction. The attachment is docketed on acceptance.
- `tests/e2e` (`attachments_test.go`): a non-PDF is refused on the page without Retry; Submit names an upload still in progress and a failed file; the upload is verified and announced; the failed file is removed by keyboard; the filing's receipt lists the attachment; the clerk sees it with `GC-PETITION.form`, and the petition is drawn with the transaction ID in its `.form`. axe-core scans the attachments while uploading, failed, and verified, and the filing detail.

- `internal/forms` (`research_examples_test.go`): every form of the research collection has a definition of the same code and edition; each example's answers are fields of it and pass its checks; each example draws with its transaction ID and its text answers; every rendition names a fictional court and says it is not the official form.
- `internal/demo`: the forms page lists each research form once, says how each is used (filed, issued by the court, or signed on the order page), and draws each example as SVG.
- `internal/forms`: definitions conform to the schemas and validate; invalid definitions and submissions are rejected for the right reason; every element stays on the page; long answers continue on later pages; values are escaped; fillable controls have unique ids and labels; issuing fills court values and refuses incomplete documents; the page and its translations.
- `internal/devserver`: submit, reject, retry, conflict, the queue, the SVG documents and their headers, and issuing.
- `internal/devserver` (`intake_test.go`): accepting opens the case with its parties and docket, in its lists and search; restricted documents stay off the docket for others; return tells the filer and uses no number; a fee waiver is docketed only once its case is open; docket entries and hearings by role, including a role held through a group.
- `internal/forms`: an account that does not balance is refused, exactly in cents, on its ending balance; an invalid amount is reported once.
- `tests/e2e` (`intake_test.go`): a conservator's account refused for not balancing, corrected, reviewed by the examiner (questions to the filer, then a recommendation), refused for acceptance until then, accepted, and read by the judge on the docket; the guardianship petition from the forms page to a hearing, across the examiner, clerk, and judge (assign, accept with Ctrl+Enter, docket by dialog, set hearing, read); a returned filing's notice to the filer; a fee waiver docketed in the open case and hidden from the examiner. axe-core scans the filing detail, the dialogs, and the opened case.
- `tests/e2e`: a filer fills a packet in the browser (shared answers, the error summary, keyboard use, drafts), files it, and gets a receipt; a clerk finds it in intake, issues the documents, and opens them. axe-core scans the picker, the packet, and the receipt.
