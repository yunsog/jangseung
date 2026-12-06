package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// KV : 상세 표의 한 줄. V 는 이미 이스케이프한 HTML (링크 포함)
type KV struct {
	K string
	V template.HTML
}

// certIDRows : 인증서 식별 정보 (일련번호 / SKI / AKI / 공개키 SHA-256). 값이 없는 것은 뺌.
// AKI 는 상위 인증서의 SKI 라서 /object 링크가 아니라 글만 보임 (SKI 로 객체를 찾는 API 가 없음)
func certIDRows(serial, ski, aki, spki string) []KV {
	var rows []KV
	for _, x := range [][2]string{{"Serial", serial}, {"SKI", ski}, {"AKI", aki}, {"Public key SHA-256", spki}} {
		if x[1] != "" {
			rows = append(rows, KV{x[0], template.HTML(`<span class="mono">` + esc(x[1]) + `</span>`)})
		}
	}
	return rows
}

func esc(s string) string { return template.HTMLEscapeString(s) }

// objLink : 객체 화면 링크. CA / TA 인증서는 CA 화면
func objLink(uri string, ca bool) template.HTML {
	if uri == "" {
		return ""
	}
	page := "/object"
	if ca {
		page = "/ca"
	}
	return template.HTML(fmt.Sprintf(`<a href="%s?uri=%s" class="mono">%s</a>`, page, url.QueryEscape(uri), esc(strings.TrimPrefix(uri, "rsync://"))))
}

func isCA(o *Obj) bool { return o.Type == "cer" && (o.Summary.Kind == "CA" || o.Summary.Kind == "TA") }

func daysLeft(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	d := int(time.Until(t).Hours() / 24)
	if time.Until(t) < 0 {
		return " (expired)"
	}
	return fmt.Sprintf(" (D-%d)", d)
}

// overlap : 자원 항목 ("a/n" 또는 "a-b") 이 target 과 겹치는지
func overlap(item string, target netip.Prefix) bool {
	if p, err := netip.ParsePrefix(item); err == nil {
		return p.Overlaps(target)
	}
	if a, b, ok := strings.Cut(item, "-"); ok {
		lo, e1 := netip.ParseAddr(strings.TrimSpace(a))
		hi, e2 := netip.ParseAddr(strings.TrimSpace(b))
		return e1 == nil && e2 == nil && lo.Compare(lastAddr(target)) <= 0 && hi.Compare(target.Masked().Addr()) >= 0
	}
	return false
}

// resList : 자원 목록 (종류마다 앞 n 개 + target 과 겹치는 것은 굵게, 겹치는 것은 n 개 밖이어도 보임)
func resList(res map[string][]any, target netip.Prefix, n int) template.HTML {
	var b strings.Builder
	for _, k := range []string{"ipv4", "ipv6", "asn"} {
		items := make([]string, 0, len(res[k]))
		for _, x := range res[k] {
			items = append(items, fmt.Sprint(x))
		}
		if len(items) == 0 {
			continue
		}
		same := target.IsValid() && ((k == "ipv4") == target.Addr().Is4()) && k != "asn"
		var show []string
		shown := 0
		for i, x := range items {
			hit := same && overlap(x, target)
			if i < n || hit {
				t := esc(x)
				if hit {
					t = "<b>" + t + "</b>"
				}
				show = append(show, t)
				shown++
			}
		}
		more := ""
		if shown < len(items) {
			more = fmt.Sprintf(` <span class="mut">+%d</span>`, len(items)-shown)
		}
		fmt.Fprintf(&b, "<div>%s %d : %s%s</div>", k, len(items), strings.Join(show, " "), more)
	}
	return template.HTML(b.String())
}

// detailRows : 객체 한 개의 중요한 정보 (해태 객체 상세 API 의 요약 범위)
func detailRows(o *Obj, target netip.Prefix, z zone) []KV {
	s := &o.Summary
	st := template.HTML(esc(o.Status))
	if o.Reason != "" {
		st += template.HTML(" " + esc(o.Reason))
	}
	rows := []KV{{"Path", template.HTML(`<span class="mono">` + esc(o.URI) + `</span>`)}, {"Status", st}, {"TA", template.HTML(esc(o.TA))}}
	if o.Type == "mft" || o.Type == "crl" { // thisUpdate / nextUpdate
		rows = append(rows, KV{"thisUpdate ~ nextUpdate", template.HTML(esc(z.long(o.NotBefore) + " ~ " + z.long(o.NotAfter) + daysLeft(o.NotAfter)))})
	} else {
		rows = append(rows, KV{"Valid", template.HTML(esc(z.long(o.NotBefore) + " ~ " + z.long(o.NotAfter) + daysLeft(o.NotAfter)))})
	}
	switch o.Type {
	case "mft":
		rows = append(rows, KV{"Number", template.HTML(esc(s.Number))}, KV{"Files", template.HTML(fmt.Sprint(s.Files))},
			KV{"CA", objLink(o.Parent, true)})
	case "crl":
		rows = append(rows, KV{"Revoked", template.HTML(fmt.Sprint(s.Revoked))}, KV{"CA", objLink(o.Parent, true)})
	case "roa":
		ps := roaPrefixHTML(s.Prefixes, target)
		rows = append(rows, KV{"AS", template.HTML(asLink(s.ASN))},
			KV{fmt.Sprintf("Prefixes (%d)", len(s.Prefixes)), ps}, KV{"Parent CA", objLink(o.Parent, true)})
	case "asa":
		var ps []string
		for _, p := range s.Providers {
			ps = append(ps, asLink(p))
		}
		rows = append(rows, KV{"Customer", template.HTML(asLink(s.Customer))},
			KV{fmt.Sprintf("Providers (%d)", len(ps)), template.HTML(strings.Join(ps, " "))}, KV{"Parent CA", objLink(o.Parent, true)})
	case "cer":
		rows = append(rows, KV{"Kind", template.HTML(esc(s.Kind))})
		rows = append(rows, certIDRows(s.Serial, s.SKI, s.AKI, s.SPKISHA256)...)
		if s.Kind == "router" { // BGPsec 라우터 인증서 : AS / SKI / 공개키 (공개키는 전체 목록에서)
			var as []string
			for _, a := range s.ASNs {
				as = append(as, asLink(a))
			}
			rows = append(rows, KV{"AS", template.HTML(strings.Join(as, " "))})
			if ks, _, _, err := listKeys(0, s.SKI, 0, 5); err == nil { // 해태 쪽 목록 API 가 SKI 로 찾아 줌
				for _, k := range ks {
					rows = append(rows, KV{"Public key", template.HTML(`<span class="mono">` + esc(k.Pub) + `</span>`)})
				}
			}
		}
		if o.Parent != "" {
			rows = append(rows, KV{"Parent", objLink(o.Parent, true)})
		}
		if s.Repository != "" {
			r := esc(s.Repository)
			if s.Notify != "" {
				r += "<br>RRDP " + esc(s.Notify)
			}
			rows = append(rows, KV{"Repository", template.HTML(r)})
		}
		if len(s.Resources) > 0 {
			counts := []string{}
			for _, k := range []string{"ipv4", "ipv6", "asn"} {
				if n := len(s.Resources[k]); n > 0 {
					counts = append(counts, fmt.Sprintf("%s %d", k, n))
				}
			}
			rows = append(rows, KV{"Resources", resList(s.Resources, target, 12) + template.HTML(`<div class="mut">`+strings.Join(counts, ", ")+`</div>`)})
		}
		if s.Repository != "" { // GBR 연락처
			if g := getPub(o.URI, s.Repository, "gbr"); g != nil {
				rows = append(rows, KV{"GBR", objLink(g.URI, false)})
			}
		}
	}
	rows = append(rows, KV{"sha256", template.HTML(`<span class="mono">` + esc(o.SHA256) + `</span>`)},
		KV{"Page", objLink(o.URI, isCA(o))})
	return rows
}

// ---- 객체 화면 / CA 화면 ----

func okURI(u string) bool {
	return len(u) < 500 && (strings.HasPrefix(u, "rsync://") || strings.HasPrefix(u, "https://"))
}

func objectPage(w http.ResponseWriter, r *http.Request) {
	p := newPage(w, r, "")
	u := r.URL.Query().Get("uri")
	type data struct {
		URI  string
		Rows []KV
		Raw  string
	}
	d := &data{URI: u}
	p.Data = d
	switch {
	case u == "":
	case !okURI(u):
		p.Err = p.T("bad_uri")
	default:
		if o := getObj(u); o == nil {
			p.Err = p.T("no_object")
		} else {
			d.Rows = detailRows(o, netip.Prefix{}, p.Z())
			b, _ := json.MarshalIndent(o, "", " ")
			d.Raw = string(b)
		}
	}
	render(w, r, p, "object")
}

type CAResp struct {
	URI        string           `json:"uri"`
	TA         string           `json:"ta"`
	Parent     string           `json:"parent"`
	Status     string           `json:"status"`
	Reason     string           `json:"reason"`
	Kind       string           `json:"kind"`
	SHA256     string           `json:"sha256"`
	NotBefore  string           `json:"notBefore"`
	NotAfter   string           `json:"notAfter"`
	Resources  map[string][]any `json:"resources"`
	Repository string           `json:"repository"`
	Notify     string           `json:"notify"`
	RepoResult string           `json:"repo_result"`
	Children   []struct {
		URI    string `json:"uri"`
		Type   string `json:"type"`
		Kind   string `json:"kind"`
		Status string `json:"status"`
	} `json:"children"`
	ChildrenTruncated bool           `json:"children_truncated"`
	Counts            map[string]int `json:"counts"`
}

type kvInt struct {
	K string
	N int
}

func caPage(w http.ResponseWriter, r *http.Request) {
	p := newPage(w, r, "")
	u := r.URL.Query().Get("uri")
	type child struct {
		Type, Status string
		Link         template.HTML
	}
	type data struct {
		URI      string
		CA       *CAResp
		Info     []KV
		Counts   []kvInt
		Children []child
		NChild   int
		Cut      bool
		Res      template.HTML
	}
	d := &data{URI: u}
	p.Data = d
	switch {
	case u == "":
	case !okURI(u):
		p.Err = p.T("bad_uri")
	default:
		var c CAResp
		if _, err := fetchT("/api/v1/ca?uri="+url.QueryEscape(u), &c, objTTL); err != nil {
			p.Err = p.T("no_object")
			break
		}
		d.CA = &c
		st := esc(c.Status)
		if c.Reason != "" {
			st += " " + esc(c.Reason)
		}
		repo := esc(c.Repository)
		if c.Notify != "" {
			repo += "<br>RRDP " + esc(c.Notify)
		}
		if c.RepoResult != "" {
			repo += " <b>" + esc(c.RepoResult) + "</b>"
		}
		parent := objLink(c.Parent, true)
		if parent == "" {
			parent = "(TA)"
		}
		d.Info = []KV{{"CA", template.HTML(`<span class="mono">` + esc(c.URI) + `</span>`)}, {"Status", template.HTML(st)}, {"TA", template.HTML(esc(c.TA))},
			{"Kind", template.HTML(esc(c.Kind))}, {"Parent", parent},
			{"Valid", template.HTML(esc(p.Z().long(c.NotBefore) + " ~ " + p.Z().long(c.NotAfter) + daysLeft(c.NotAfter)))},
			{"Repository", template.HTML(repo)}, {"sha256", template.HTML(`<span class="mono">` + esc(c.SHA256) + `</span>`)}}
		for k, n := range c.Counts {
			d.Counts = append(d.Counts, kvInt{k, n})
		}
		sort.Slice(d.Counts, func(i, j int) bool { return d.Counts[i].K < d.Counts[j].K })
		d.Res = resList(c.Resources, netip.Prefix{}, 300)
		sort.SliceStable(c.Children, func(i, j int) bool { // CA 먼저, 거부된 것 먼저
			a, b := c.Children[i], c.Children[j]
			if (a.Type == "cer") != (b.Type == "cer") {
				return a.Type == "cer"
			}
			if (a.Status == "valid") != (b.Status == "valid") {
				return a.Status != "valid"
			}
			return a.URI < b.URI
		})
		d.NChild, d.Cut = len(c.Children), c.ChildrenTruncated
		for i, ch := range c.Children {
			if i == conf().MaxRows {
				break
			}
			t := ch.Type
			if ch.Kind != "" {
				t += " " + ch.Kind
			}
			d.Children = append(d.Children, child{t, ch.Status, objLink(ch.URI, ch.Type == "cer" && ch.Kind != "router")})
		}
	}
	render(w, r, p, "ca")
}

// roaPrefixHTML : ROA 의 prefix 가 수천 개일 수 있음 -> target 과 겹치는 것만 먼저 보이고, 나머지는 접어 둠 (펼치면 전체)
func roaPrefixHTML(all []roaPfx, target netip.Prefix) template.HTML {
	const keep = 8 // 겹치는 것이 없을 때 앞에서 보이는 개수
	var hit, rest []string
	for _, p := range all {
		t := fmt.Sprintf(`<a href="/explorer?prefix=%s">%s</a>-%d`, url.QueryEscape(p.Prefix), esc(p.Prefix), p.MaxLength)
		if pp, err := netip.ParsePrefix(p.Prefix); err == nil && target.IsValid() && pp.Overlaps(target) {
			hit = append(hit, "<b>"+t+"</b>")
		} else {
			rest = append(rest, t)
		}
	}
	for len(hit) == 0 && len(hit) < keep && len(rest) > 0 { // 겹치는 것이 없으면 앞쪽 몇 개만
		hit = append(hit, rest[0])
		rest = rest[1:]
	}
	out := strings.Join(hit, " ")
	if len(rest) > 0 {
		out += fmt.Sprintf(` <details><summary>+%d</summary><div class="pfx">%s</div></details>`, len(rest), strings.Join(rest, " "))
	}
	return template.HTML(out)
}

// keyInfoPage : 라우터 키 표에서 줄을 펼칠 때 불러 가는 조각 (/keyinfo?as=&ski=). 그 키의 BGPsec 라우터 인증서 상세만 HTML 조각으로 돌려줌.
// 해태에서 AS 의 라우터 인증서를 받아 SKI 가 같은 것을 고름 (SKI 로 바로 찾는 API 가 없음)
func keyInfoPage(w http.ResponseWriter, r *http.Request) {
	p := newPage(w, r, "")
	q := r.URL.Query()
	asn, _ := strconv.ParseUint(strings.TrimPrefix(strings.ToUpper(q.Get("as")), "AS"), 10, 32)
	ski := strings.ToUpper(q.Get("ski"))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if asn == 0 || !isSKI(ski) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("bad_asn")))
		return
	}
	var l ObjList
	if _, err := fetchT(fmt.Sprintf("/api/v1/objects?kind=router&as=%d&limit=100", asn), &l, objTTL); err != nil {
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("api_none")))
		return
	}
	for i := range l.Objects {
		o := &l.Objects[i]
		if strings.ToUpper(o.Summary.SKI) != ski {
			continue
		}
		rows := detailRows(o, netip.Prefix{}, p.Z())
		rows = append(rows, KV{"Object", objLink(o.URI, false)})
		var buf bytes.Buffer
		tmplFor(p.Lang).ExecuteTemplate(&buf, "kvtable", rows)
		w.Write(withBase(r, buf.Bytes()))
		return
	}
	fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("no_object")))
}

// aspaInfoPage : ASPA 카드에서 펼칠 때 불러 가는 조각 (/aspainfo?as=). ASPA 객체 내용 + 인증서 경로 (ASPA -> CA -> TA) 를 HTML 조각으로 돌려줌
func aspaInfoPage(w http.ResponseWriter, r *http.Request) {
	p := newPage(w, r, "")
	asn, _ := strconv.ParseUint(strings.TrimPrefix(strings.ToUpper(r.URL.Query().Get("as")), "AS"), 10, 32)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if asn == 0 {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("bad_asn")))
		return
	}
	c := aspaCard(asn, p.Z())
	if c == nil || c.Missing {
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("no_object")))
		return
	}
	var buf bytes.Buffer
	buf.WriteString(`<div class="mut">` + esc(p.T("sub_chain_aspa")) + `</div>`)
	if c.NoTA {
		fmt.Fprintf(&buf, `<p class="warn">%s</p>`, esc(p.T("no_ta")))
	}
	if c.Expire != "" {
		fmt.Fprintf(&buf, `<p class="mut">%s : %s</p>`, esc(p.T("aspa_expiry")), esc(c.Expire))
	}
	tmplFor(p.Lang).ExecuteTemplate(&buf, "chaintable", map[string]any{"T": p.T, "C": *c})
	w.Write(withBase(r, buf.Bytes()))
}

const pofPage = 50 // "이 AS 를 provider 로 둔 곳" 한 쪽에 보이는 수

// providerOfPage : "이 AS 를 provider 로 둔 곳" 을 펼칠 때 불러 가는 조각 (/providerof?as=&pg=).
// 해태 /aspas?as= 는 customer 이거나 provider 인 ASPA 를 모두 주므로 customer 가 자기 자신인 것은 뺌.
// 줄을 누르면 그 customer 의 ASPA 인증서 경로 (/aspainfo) 를 불러옴. 쪽은 조각 안에서 넘김 (a.pgf, app.js)
func providerOfPage(w http.ResponseWriter, r *http.Request) {
	p := newPage(w, r, "")
	q := r.URL.Query()
	asn, _ := strconv.ParseUint(strings.TrimPrefix(strings.ToUpper(q.Get("as")), "AS"), 10, 32)
	pg, _ := strconv.Atoi(q.Get("pg"))
	pg = max(pg, 0)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if asn == 0 {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("bad_asn")))
		return
	}
	rows, total, _, err := listASPA(uint32(asn), pg*pofPage, pofPage)
	if err != nil {
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("api_none")))
		return
	}
	var b strings.Builder
	b.WriteString(`<div class="pof"><table><tr><th>Customer</th><th>Providers</th><th>` + esc(p.T("expires")) + `</th></tr>`)
	for _, a := range rows {
		if uint64(a.Customer) == asn {
			continue
		}
		var ps []string
		for _, x := range a.Providers {
			ps = append(ps, asLink(x))
		}
		fmt.Fprintf(&b, `<tr class="tg" title="%s"><td>%s</td><td>%s</td><td>%s</td></tr>`+
			`<tr hidden class="dt"><td colspan="3"><a class="kfetch" href="/aspainfo?as=%d" hidden></a><span class="mut">%s</span></td></tr>`,
			esc(p.T("click_aspa")), asLink(a.Customer), strings.Join(ps, " "), p.Z().epoch(a.Expires), a.Customer, esc(p.T("loading")))
	}
	b.WriteString(`</table>`)
	if pages := (total + pofPage - 1) / pofPage; pages > 1 { // 쪽 막대 : 이전 / n / N / 다음
		b.WriteString(`<p class="mut">`)
		if pg > 0 {
			fmt.Fprintf(&b, `<a class="pgf" href="/providerof?as=%d&pg=%d">‹</a> `, asn, pg-1)
		}
		fmt.Fprintf(&b, `%d / %d`, pg+1, pages)
		if pg+1 < pages {
			fmt.Fprintf(&b, ` <a class="pgf" href="/providerof?as=%d&pg=%d">›</a>`, asn, pg+1)
		}
		b.WriteString(`</p>`)
	}
	b.WriteString(`</div>`)
	w.Write(withBase(r, []byte(b.String())))
}

// objChainPage : 만료 임박 등 객체 목록에서 줄을 펼칠 때 불러 가는 조각 (/objchain?uri=). 그 객체의 인증서 경로 (TA -> CA -> 객체)
func objChainPage(w http.ResponseWriter, r *http.Request) {
	p := newPage(w, r, "")
	uri := r.URL.Query().Get("uri")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if !okURI(uri) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("bad_uri")))
		return
	}
	c := Card{ROA: uri}
	fillChain(&c, uri, "", netip.Prefix{}, p.Z())
	if c.Missing {
		fmt.Fprintf(w, `<p class="mut">%s</p>`, esc(p.T("no_object")))
		return
	}
	var buf bytes.Buffer
	if c.NoTA {
		fmt.Fprintf(&buf, `<p class="warn">%s</p>`, esc(p.T("no_ta")))
	}
	tmplFor(p.Lang).ExecuteTemplate(&buf, "chaintable", map[string]any{"T": p.T, "C": c})
	w.Write(withBase(r, buf.Bytes()))
}
