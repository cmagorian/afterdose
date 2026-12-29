# Hosted version for clinicians

Questions to resolve before a public, paid launch. Each needs an owner and a written answer. This list draws no legal conclusions.

## Data agreements

- [ ] Will the app host sign a HIPAA Business Associate Agreement, and on which plan?
- [ ] Will the database provider sign a BAA? Will the backup and log stores?
- [ ] Does any other service that sees patient data (email, error tracking, scheduler) need a BAA?
- [ ] Has Dexcom granted Full Access for this app? What does its data licence allow for storage, display, and combining with other sources?
- [ ] Is there a sanctioned data agreement with MiniMed for CareLink data? Without one, what dose route remains?

## Regulatory scope

- [ ] Does counsel agree the app stays outside FDA device scope as clinical decision support? The app shows raw values and summary statistics today.
- [ ] Which planned features would change that answer (alerts, dose suggestions)?
- [ ] Which state privacy laws apply beyond HIPAA?

## Product and operations

- [ ] How are clinics separated? Today every clinician sees every patient, so multi-clinic tenancy needs a clinic boundary on users, patients, and audit rows.
- [ ] How long are audit rows kept, where, and who can read them?
- [ ] How long are raw source files and tokens kept after a patient unlinks or leaves?
- [ ] How are patients told about a broken link, and by which channel?
- [ ] What are the backup, restore, and breach-notification procedures, and have they been tested?
- [ ] How is billing handled (per clinic, per clinician, per patient), and does the billing provider ever see patient data?
- [ ] Who signs the terms of service and privacy policy, and who approved them?
