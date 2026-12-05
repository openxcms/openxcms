# ADR 0032: Notices and service through the outbox, archival PDF/A from SVG, and signed orders

- Status: Accepted
- Date: 2026-12-04

## Context

Roadmap step 7 also asks for:

- notices and service records through the outbox;
- issued documents rendered from SVG, with PDF/A for archival copies and server-side pagination of overflowing text ([forms](../forms.md));
- entering orders from the workspace: the judge fills in and signs the order form (a `form` command), then its case-type event runs.

Until now a case type's notice effect only reached staff and appearing counsel as court notices, the system recorded no service, and nobody kept an address of record. Issued orders were drafts "Generated for signature", with no signing step. The Spanish catalogs in step 7 are deferred, at the user's direction.

The court browser's signature (ADR 0017) is deferred with the rest of the court browser (roadmap step 6). The signature here is the court's electronic signature on a fresh staff sign-in. It is not the workstation-bound signature that ADR 0017 describes.

## Decision

### Addresses and notices

1. **A participant's mailing address is historized** (`party_address`, with `valid_during` and `recorded_during`, through `internal/history`). A filing records it from the packet's participant `address` key (packet spec 5).
2. **A notice effect sends a `party_notice` to each participant in the audience's roles,** in the same transaction as the event (`casework.sendNotices`):
   - **Through counsel, electronically.** A participant with appearing counsel is served through counsel: a court notice to each attorney (`env.Notice`) and a `service_record` at once, by "Court electronic service".
   - **By mail.** Anyone else with an address of record gets a notice by mail. Its outbox message (`party.notice.mail`) carries IDs only, no address or name.
   - **No address.** A participant without one gets a notice with method `none`. The case shows "Needs an address".
3. **Mailed service is confirmed by the delivery worker.** `delivery.MailSender` hands the notice to the mail house, then submits `service.record` { noticeId, mailedOn } under the authority `service:mail`. Its request ID is derived from the notice, so a repeated delivery confirms once. The queue database lets the delivery role insert only that command type under that authority (policy `command_mail_service`). The processor accepts a mailed confirmation from nobody else.
4. **The clerk records other service** from a proof of service: `service.record` { participantKey, method: personal | substituted | mail, servedOn, servedBy }. It writes a court event `service_recorded` and a docket entry "Proof of service: …". A date of service in the future is refused.
5. **`party_notice` and `service_record` are append-only.** A notice has at most one service record.

### Archival PDF/A

6. **`internal/pdfa` writes PDF/A-2b from the court's SVG.** It reads only what `internal/forms` draws: rect, line, circle, straight paths, and text. Each top-level page group becomes a page. It refuses anything else, such as transforms, curves, and images, rather than drop it.
   - **Fonts:** DejaVu Sans and Sans Bold, embedded and subset as CIDFontType2 with a ToUnicode map, so the text can be extracted and searched.
   - **Color:** an sRGB output intent.
   - **Metadata:** XMP with the PDF/A identification.
   - **Deterministic:** the same SVG and metadata give the same bytes.
   
   PDF is produced only from SVG, as AGENTS.md requires.
7. **Pagination stays in Go.** `internal/forms` lays out overflowing text, such as declarations, across pages before drawing. The layout allows the wider DejaVu glyphs, so the archival copy paginates the same way as the SVG.
8. **Every issued document and every signed order gets an archival rendition.** It is a separate `document_version` with `source_version_id` and `rendition = 'archival'`, stored write-once like any document. The processor needs the fonts (`-font-dir`) and does not start without them.

### Signed orders

9. **An order packet** (packet spec 5, `order:`) has exactly one court-issued form, which the judicial officer files. It may name the case type event that entering it runs, and map the order's answers to the event's input (`order.fields`: an answer, a mapping of options, or the participants named). An order without an event, such as a fee waiver order, is docketed only.
10. **The judge signs on the order page.** It is the forms page generated with `formgen -orders`, which offers only order packets. The workspace's **Sign an order** is a `form` command that opens it for the selected case (`case.id`). The page fills in the court's draft (`GET /api/v1/cases/{id}/order-draft`), and the judge completes the order and signs. Signing sends `order.sign` { packet, lang, forms } with target { caseId }. The API asks for a fresh sign-in, as it does for break-glass access.
11. **`order.sign` keeps the order as the judge signed it.** Only a judicial officer of the case type may sign. The processor sets the case number, the judge, and the date itself, whatever the form said, then stamps the signature ("/s/ Name", with the date and time). It stores:
    - the `.form` document with its `Signature`;
    - its archival PDF/A;
    - a `court_order` row;
    - the court event `order_signed`.
    
    The outcome carries `orderId` (events 1.7).
12. **`order.enter` { orderId } is the clerk's.** With an event, it runs the event through the engine with the order as input (`OrderEntry.OrderInput`). The event's guard, records, deadlines, docket entry, and notices then apply, as for any case event. Without an event, it writes the court event `order_entered` and a docket entry. A confidential order is docketed as "Order entered (confidential).", without its title or document. A trigger lets an order be entered only once.
13. **The case's documents are served by the API** (`GET /api/v1/cases/{id}/documents/{doc}`). A `.form` is drawn as SVG and an archival rendition is served as PDF. Only documents on the case's docket and its signed orders are served. Confidential ones are for staff, and reads of restricted material are audited first (ADR 0028).

## Consequences

- Entering the appointment order changes the case's state, records the appointment and its powers, sets the deadlines that follow, dockets the order, and serves notice, all in one transaction from the judge's signed document.
- **Not done yet:**
  - Signed orders waiting for entry show on the case (`pendingOrders`), not as tasks in a work queue, because the API does not list case tasks in queues.
  - The development mail house only logs IDs.
  - Returned mail, re-service, and proof-of-service documents uploaded with `service.record` are later work.
  - No PDF/A validator runs in CI. The tests check the structure: cross-reference offsets, XMP, the output intent, fonts that parse, and text that extracts through ToUnicode. veraPDF should run in CI before production.
  - Spanish catalogs for notices and orders are deferred (roadmap step 7).
- The signature proves which staff account signed, at a fresh sign-in. Binding it to an enrolled workstation waits for the court browser (ADR 0017).
