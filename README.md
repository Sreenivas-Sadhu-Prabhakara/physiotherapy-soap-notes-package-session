# Physiotherapy SOAP Notes & Package-Session Tracker

Part of **Open MSME**, free and open-source tools for micro and small businesses in India and the Philippines.
Hub: https://sreenivas-sadhu-prabhakara.github.io/openmsme/

## What it does

The tool keeps a physiotherapy clinic's patient record in one append-only log on your own machine:

- **SOAP note for each visit.** An empty section is saved but counted as incomplete. A note is changed only by an amendment with a reason, and the original stays visible.
- **Package wallet.** Recording a visit as "from a package" takes a session from the package that covers the visit's date. Sessions left, used and unused value are always worked out by replaying the log. Nothing is stored as a running total.
- **Renewals board.** It shows packages that are exhausted, lapsing soon or lapsed with sessions unused, plus patients with few sessions left. It also lists visits that no package covered (revenue leak) and patients with no package at all. It always says how many patients and packages it checked.
- **Assessments and progress.** Measures are range of motion (degrees), MRC muscle grade (0–5, with optional + and −), 0–10 pain, and any named outcome score. The first reading is compared with the latest, each measure is read the right way round, and left and right are never compared with each other.
- **Home-exercise plans.** Each plan is written as a message, with a `wa.me` link that opens your own WhatsApp, a copy of the text, and a printable sheet. A plan stays "prepared" until you mark it given yourself.
- **Therapist utilisation.** Sessions given against the sessions available in force on each day, with patient count and incomplete notes per therapist.
- **Corrections.** A void or an amendment is a new entry and the original is kept. Before a void is saved, the tool lists every other visit whose package would change because of it.

## Who it's for

Physiotherapy, rehabilitation and chiropractic clinics that sell multi-session packages, from a solo practitioner to a clinic with a few therapists.

## The named rules it implements

There is no statute behind the package logic. The thresholds are the clinic's own settings. The table lists the external scales and formats the tool relies on.

| What | How the tool uses it | Source (checked 28 Dec 2026) |
|---|---|---|
| MRC muscle power scale, 0–5 | Grade validated; + and − accepted and ordered 4− < 4 < 4+; change reported in steps, not arithmetic | UKRI, MRC Muscle Scale: https://www.ukri.org/councils/mrc/facilities-and-resources/find-an-mrc-facility-or-resource/mrc-muscle-scale/ ; MSD Manual, Grades of Muscle Strength: https://www.msdmanuals.com/professional/multimedia/table/grades-of-muscle-strength-a |
| Numeric pain rating scale, 0–10, higher = more pain | Whole numbers 0–10; lower is better | Shirley Ryan AbilityLab, Rehabilitation Measures: https://www.sralab.org/rehabilitation-measures/numeric-pain-rating-scale |
| WhatsApp click to chat `https://wa.me/<number>?text=` | Full international number, no `+`, no leading zero; text URL-encoded | WhatsApp Help Center: https://faq.whatsapp.com/5913398998672934/ |
| Data Privacy Act of 2012 (Philippines, RA 10173) | Named only: health information is sensitive personal information. The tool does not implement the Act | https://privacy.gov.ph/data-privacy-act/ |
| Digital Personal Data Protection Act, 2023 (India) | Named only. The tool does not implement the Act | India Code: https://www.indiacode.nic.in/bitstream/123456789/22037/2/a2023-22.pdf |

The tool ships **no** normal ranges of motion, no thresholds for a clinically important change, and no questionnaire scoring ranges. They vary by population and study, so the tool reports the arithmetic change and leaves the judgement to the therapist. For a named outcome score (ODI, LEFS, …), the therapist says whether higher or lower is better, and that choice is saved inside each reading. If two readings disagree on direction, they are not compared.

Clinic conventions, all editable under Settings: warn at **2** or fewer sessions left, and **14** days before a package lapses. Both are this tool's defaults, not anyone's rule.

## Install and run

Go 1.25 or newer, standard library only.

```sh
go build -o physio .
./physio -addr 127.0.0.1:8080 -data ./clinic-data.json
```

Open the address it prints. The data file is created on the first save, with permissions `0600`. Back up by copying it, or use "Download a backup copy" under Settings & data. The file name carries the date only, never a patient's name.

Tests: `gofmt -l .`, `go vet ./...` and `go test ./...`.

## How a visit is matched to a package

1. Only live (not voided) visits marked "from a package", and only live packages of the same patient, are considered.
2. Visits are taken in order of visit date, then entry number. A visit typed in late therefore gives the same totals as one typed on the day.
3. Each visit takes the package that covers its date (first usable day ≤ visit date ≤ valid until) and still has sessions. Among those, the one that lapses first wins. A package with no end date is used last. Ties go to the earliest start, then the earliest sale.
4. If no package qualifies, the visit is **not covered**. It is never drawn from a lapsed or not-yet-started package.

Money is held in integer paise or centavos and typed as text, so it never passes through a binary float. The unused value of a package is price × sessions left ÷ sessions, rounded half up to the nearest paisa or centavo. Utilisation is worked in integers and rounded half up to one decimal.

## Who can read the data

Everything is in the one JSON file given by `-data`. The file holds patients' names, phone numbers, conditions and clinical notes. It can be read by whoever can log in to the computer account that runs the tool, by an administrator of that computer, and by anyone holding a copy (a backup, a pen drive). The server listens on the loopback address only and makes no outbound network connection.

## Scope and accuracy: what it does NOT do

- **It sends nothing.** There is no SMS, WhatsApp or email. It prepares text and a link, and "marked sent" is your own statement. The tool cannot see whether a message arrived.
- **No sync.** One data file on one machine. Two computers do not share a record.
- **Not a billing system.** It does not issue receipts or tax invoices, and it does not calculate GST or VAT.
- **No compliance claim.** Using it does not make a clinic compliant with RA 10173, the DPDP Act, any health-records retention rule, or any professional regulator's documentation standard.
- **No tamper evidence.** The log is append-only through the interface: there is no edit or delete path. But the JSON file itself is plain text that anyone with access can change. On load, the file is replayed through the same rules used when entries are recorded, so a file that is cut off, renumbered or holding an impossible entry is refused. A careful hand edit that still obeys the rules would not be detected.
- **No scheduling.** It records visits that happened. Visits in the future are refused.
- **No clinical judgement.** It reports whether a measure went up or down. It does not say whether that change matters.
- A void cannot be undone. Record the entry again instead.

MIT licensed.
