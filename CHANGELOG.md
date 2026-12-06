# Changelog

All notable changes are listed here. Format: [Keep a Changelog](https://keepachangelog.com/), versioning: [SemVer](https://semver.org/).

## [0.5.0] - 2026-12-05

The version jumps from 0.1.0 to 0.5.0 so that Jangseung and Haetae carry the same number (Haetae 0.5.0 and Jangseung 0.5.0 belong together).

### Changed
- Lists (VRP / ASPA / router keys), the router-key lookup in Explorer and the public key on a router certificate now read one page at a time from Haetae's list API (`/api/v1/vrps`, `/aspas`, `/router-keys`) instead of loading the whole `/json-delta` (85 MB) into memory. No wait after a restart, far less memory. **Requires Haetae 0.5.0 or newer.**
- `[cache] refresh` is no longer used (still accepted).
- Times: the English pages now show all times in UTC (Korean pages keep KST, UTC+9). This covers every screen: status, history chart and table, changes, lists, explorer cards and certification paths, object / CA details, and router-key and ASPA panels.
- CA tree: CA boxes are no longer named from AS numbers (name-table `asn` lines or bgp.tools); a CA that mixes several organisations' ASes could get a wrong name. Names from `ta` / `repo` / `repoeq` / `uri` lines (APNIC, KRNIC, …) stay. The old method is kept in the code, switched off (`caNameByASN`).

### Fixed
- CA tree: an RIR intermediate CA that holds a few scattered member AS numbers is no longer labelled with one member's name (e.g. an APNIC CA shown as "PCCW Global"). Name-table `asn` rules and the automatic AS name now apply only to CAs with at most 20 child CAs.
- Public Repositories / Rejected objects screens no longer show the Haetae host's cache directory paths or its local resolver address in error texts.
- English wording: "Customers that list this AS as a provider", placeholder while a router key row loads, documentation prefix in the input error example.

### Added
- `/favicon.ico` (16 / 32 / 48 px) next to the SVG icon, and `/robots.txt` that lets crawlers read the main pages but asks them to skip list, tree, detail and query (`?`) addresses.
- CA tree: a CA that runs its own repository (delegated, not hosted by an RIR / NIR / publication service) is labelled with the folder name in its repository URI (Krill `repo/<name>/`, e.g. `paradoxnetworks`), unless that looks random (uuid / hex). Hosted repositories are listed as `hosted` lines in the name table. These names are also searchable. 180 of 56,422 CAs on 2026-11-22.
- Explorer accepts an operator name too (e.g. `SK Broadband`, `Cloudflare`): it shows the AS lookup for the best match (exact name first) and lists other matching ASes as links; a CA name (e.g. `KRNIC`) links to the CA tree.
- Top menu order: Status, Lists, Explorer, CA tree, History, …
- CA tree: a CA holding exactly one AS number (and at most 20 child CAs, not a TA) is labelled with that AS's name from bgp.tools, after name-table lines and delegated folder names. 36,362 of 56,422 CAs on 2026-11-22.
- CA tree: clicking a CA now also expands the ROAs and ASPAs it issued (gold / blue boxes, after its child CAs, 30 at a time like CAs; rejected ones in red). A CA with no child CA but with ROAs (e.g. KRNIC, 71 ROAs) can now be expanded; its box shows ▸ before the count.
- Explorer / ASPA / object certification paths: a TA or CA step also shows the name the CA tree gives it (e.g. `TA APNIC`, `CA TOT Public Company Limited`, `CA KRNIC from ARIN`). CAs without a name in the tree (shown there by repository host) show no name.
- CA tree: a CA holding 2 to 10 AS numbers (same limits: at most 20 child CAs, not a TA) is labelled with what their bgp.tools names have in common: the name if all are the same (ignoring case and company suffixes), else the leading words they all share (`Hetzner Online | Hetzner Cloud - Ashburn` → `Hetzner`; a single very common word such as "United", "China" or "Taiwan" is not used), else a name held by more than half of them. Otherwise no name, since the CA may mix several organisations. On 2026-11-22 this names about 5,320 of the 5,837 such CAs (2 to 5 AS: 4,944 of 5,411; 6 to 10 AS: about 375 of 426).
- CA tree: CAs with no child CA get a lightly tinted box.
- Status: new CA card (total of the per-TA CA counts) before VRP; the router-key card is labelled "Router keys" in both languages. The per-TA table now shows CA, VRP, ASPA and router-key counts (was VRP only). CA counts (valid CA certificates under each TA, the TA itself not included) come from Haetae's object search totals, ASPA / router-key counts from reading Haetae's list API; both once per serial. An ASPA listed under several TAs counts for each.
- Status: the VRP card is split into "VRP IPv4" and "VRP IPv6" cards, and the per-TA table into "VRP IPv4" / "VRP IPv6" columns, from Haetae's status (`vrps_v4`, `vrps_v6`, `vrps_per_ta_v4`, `vrps_per_ta_v6`). The two cards add up to the RTR count without duplicates; per-TA numbers count a VRP published under two TAs once for each, so their sum can be larger. With an older Haetae that lacks these fields the cells show "–". **Requires Haetae 0.5.0 (with the 2026-11-22 status fields) for these numbers.**
- Browser tab icon is larger: the favicon is cropped to the upper part of the mark (face and hat, no empty border), and its address got a version (`/favicon.svg?v=3`) so browsers drop the cached one.
- CA tree: ROA boxes (gold) and ASPA boxes (blue) in a search result are tinted so they stand out from CAs.
- CA tree: CAs issued under APNIC's per-source intermediate CAs (resources that came from ARIN / RIPE / AFRINIC / LACNIC) get the source after their name, e.g. `KRNIC from ARIN`, `JPNIC from RIPE` (new `issuer` lines in the name table, matched on the folder the certificate is published in). NIR names no longer carry a country tag (`KRNIC`, `JPNIC`, …).
- CA tree: JPNIC's member CAs are no longer all labelled "JPNIC" (the rule now matches JPNIC's own repository only); NIXI / PROK under repo2.nkn.in are no longer labelled "NKN".
- CA tree: each CA box also shows how many valid ROAs that CA issued itself (`▸ 5 CA · ROA 12`).
- CA tree: the hover text lists the resources themselves when there are few (up to 8 per family: IPv4 / IPv6 / AS; ROA prefixes with maxLength; ASPA providers), otherwise their count.
- CA tree search by name: a CA name from the name table (e.g. `KRNIC`) draws the path to those CAs; an operator name (e.g. `SK Broadband`, `Cloudflare`, from the name table and bgp.tools) draws that AS's ROA / ASPA paths like an AS lookup, and other matching ASes are offered as links. CA names come from an index Jangseung builds from Haetae's CA list (30 s after start, then every 6 h and on reload).
- Certificate pages (TA / CA / router) show serial number, SKI, AKI and the SHA-256 of the public key (needs Haetae 0.5.0). Router certificates also show the full public key.
- Router key tables (Explorer, Lists): click a row to expand the BGPsec router certificate behind it (validity, serial, SKI / AKI, public key and its SHA-256, parent, link to the object). Loaded on first click only.
- Status page: right after Haetae restarts (before its first run ends) it says "Haetae is starting" and refreshes by itself, instead of showing zeros and "not applied".

## [0.1.0] - 2026-11

First public release.

### Added
- Public web UI for the HTTP API of Haetae (RPKI relying party), read-only, Korean / English, day / night, mobile friendly:
  - **Status**: health, serial, VRP / ASPA / router key counts, last run.
  - **Explorer**: route origin validation (AS + prefix), AS lookup, prefix lookup (covering / more-specific VRPs, a "no match" tag for VRPs whose maxLength is too short), ASPA path check, certification path (TA → CA → ROA), one ROA card per ROA.
  - **Lists**: all VRPs, ASPAs and router keys with search and numbered paging (with a jump-to-page box).
  - **History / Changes**: VRP count per run, held runs with reasons, per-serial delta (ASPA shown as `customer → providers`).
  - **Operations**: repository state, rejected objects, expiring objects, object search, unsafe VRPs.
  - **Internal** (optional, off by default): summary, SLURM, RTR clients, shown only to requests carrying a secret header added by your reverse proxy after login.
- Config file (`/etc/jangseung/jangseung.conf`, same format as Haetae): Haetae URL, listen address, internal screens, `require_login` (staff-only installs), trusted proxies, default language, cache and request limits. `-check`, `-c`, `-listen`, `-haetae`, `-version`; `systemctl reload` re-reads it.
- Static binary (`CGO_ENABLED=0`, about 9 MB), Go standard library only.
- systemd unit: `Type=notify`, watchdog that asks Jangseung's own page, reload, sandboxing (`systemd-analyze security` about 1.4).
- Security: CSP and other security headers, input validation, cap on new requests to Haetae per second (`upstream_rps`), proxy headers trusted only from `trust_proxy`, constant-time key comparison.
- Documentation: manuals (Korean / English), slides (Korean / English), nginx example.

[0.1.0]: https://github.com/yunsog/jangseung/releases/tag/v0.1.0
