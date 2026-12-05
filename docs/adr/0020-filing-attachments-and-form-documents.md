# 0020. Attachments upload before the filing; completed forms are stored as .form documents

- Status: Accepted
- Date: 2026-12-03
- Builds on: [ADR 0006](0006-svg-court-forms.md) (court forms in SVG; filed documents accepted as received)

## Context

Filers need to attach documents to a filing: bank statements with an account, a medical declaration with a petition, an appraisal with an inventory. These are files, usually PDF, that the filer already has. A filing is one command ([ADR 0003](0003-postgresql-command-queue.md)), and a command is a small JSON row in the queue database. A 20 MB PDF does not belong in it.

An attachment that failed to arrive, or arrived damaged, must never become part of a filing that the filer believes is complete. The filer has to know, before submitting, that every file reached the court intact. The court has to know the same thing at commit time.

The forms a filer completes on the court forms page were stored only as SVG drawn at filing time. That SVG is one rendition of the answers. It is not the answers, and it cannot be redrawn, translated, checked again, or rendered to PDF/A from the definition later.

## Decision

**Attachments upload first, to staging.**

- The filing page uploads each file on its own, before the filing, with `POST /api/v1/uploads`. The API streams the bytes to a staging area in object storage, not to a database. It computes the SHA-256 digest and size as it streams.
- **Court policy decides what is accepted.** For the pilot: PDF only, checked by the file's content (`%PDF-`), not its name or the browser's claimed type; at most 25 MiB a file, and 20 files a filing. A refused file gets a reason the filer can act on.
- The answer is `{ uploadId, name, mediaType, size, sha256 }`. The upload belongs to the user who sent it and expires if no filing uses it within 24 hours.
- **The filer sees it verified.** The page computes the file's SHA-256 itself before sending. An attachment is *verified* only when the court's digest and size equal the page's own. Until every attachment is verified, Submit is refused on the page, with each unfinished or failed file named and linked. A failed file can be retried or removed.
- **The court verifies it again at commit.** `filing.submit` names each attachment as `{ upload, sha256, title }`. The command processor refuses the whole filing if any upload is missing, expired, another user's, already used, or has a different digest. Otherwise, in the same transaction as the filing, it records a `DocumentVersion` for each attachment with its media type and digest. It moves the bytes from staging to WORM storage. The attachment is stored as received, as ADR 0006 requires.

**Completed forms are stored as .form documents.**

- A completed form is a JSON document with the extension `.form` and media type `application/vnd.opencms.form+json` ([schema](../../schemas/completed-form.v1.schema.json)):

  ```json
  { "name": "GC-PETITION", "version": 2, "transactionId": "…", "values": { "respondent_name": "…" } }
  ```

  `name` is the form's code and `version` its edition. `values` holds every answer, keyed by field id. `transactionId` is the ID of the command that created the document: the `filing.submit` for a filed form, the `filing.issue` for a document the court issues.
- The `.form` is the stored document, the `DocumentVersion`'s bytes. Its digest is what the record keeps.
- **Displaying a .form draws it.** The form's definition at that edition draws the completed SVG form. Every page carries, in small type at its foot, "Transaction ID: …". An edition that is no longer defined cannot be drawn, so definitions stay available for as long as their documents are kept. The PDF/A archival copy is drawn the same way ([ADR 0006](0006-svg-court-forms.md)).

## Consequences

- Large files never pass through the queue, and the filing command stays small.
- A filing cannot be committed with an attachment the court did not receive intact. The filer learns of a failed upload before submitting, not from a rejection.
- The API writes object storage staging as well as the queue database and annotation databases. It still never connects to the primary ([ADR 0002](0002-command-processor-owns-the-primary.md)). Staging needs a lifecycle rule that deletes expired uploads.
- A filed or issued form can be redrawn, translated, or checked against its definition at any time. Every page names the transaction that produced it, which ties a printed copy to the audit trail.
- Form definitions become records: deleting an edition would make its documents undrawable.
- Virus scanning of uploads, PDF/A validation of filed PDFs, and per-court or per-packet policies are not built yet.
- The development server keeps uploads and documents in memory, verifies them the same way, and serves both the rendered SVG and the stored `.form` file.
