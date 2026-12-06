package main

// CA 인증 구조도 (TA -> CA 계층). 전체 CA 가 5 만 개가 넘어 한 번에 못 그림
// -> 화면은 TA 만 보이고, 노드를 누르면 그 CA 의 자식 CA 와 그 CA 가 낸 ROA / ASPA 를 /treedata 로 불러 펼침 (CA 먼저, 11-22 ROA / ASPA 더함).
// 한 번에 treePage 개까지만 (더 있으면 "더 보기" 노드). 자식마다 해태 /api/v1/ca 를 한 번씩 부름 (objTTL 캐시).
// 2 단계 (특정 CA 중심 = 위 사슬 + 아래) 는 같은 JSON 을 `up=1` 로 부르면 parent 를 따라 TA 까지 올라가게 할 예정.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const treePage = 30 // 한 번 펼칠 때 불러오는 자식 CA 수 (해태 호출 수 = 이 값)

// TreeNode : 그림의 노드 하나 (CA 인증서 한 장)
type TreeNode struct {
	URI      string `json:"uri"`
	Label    string `json:"label"`  // TA 이름 또는 저장소 호스트
	Status   string `json:"status"` // valid / rejected ...
	Kind     string `json:"kind"`   // TA / CA
	NotAfter string `json:"notAfter"`
	Host     string `json:"host,omitempty"`   // 이름표로 바꾸기 전 표시 (TA 이름 / 저장소 호스트), 툴팁용
	Kids     int    `json:"kids"`             // 자식 CA 수
	Leaves   int    `json:"leaves,omitempty"` // 이 CA 가 낸 ROA / ASPA 수 (거부 포함) = CA 뒤에 펼쳐지는 상자 수
	ROAs     int    `json:"roas,omitempty"`   // 이 CA 가 직접 낸 정상 ROA 수 (해태 /ca 의 counts "roa valid")
	Res      string `json:"res"`              // 자원 요약 (v4 / v6 / asn 개수)
	ResText  string `json:"rest,omitempty"`   // 툴팁용 자원 내용 : 갈래마다 몇 개 (resListMax) 이하면 다 적고, 많으면 개수만
	Type     string `json:"type,omitempty"`   // cer / roa / asa (조회 경로에서만)
	Parent   string `json:"parent,omitempty"` // 부모 URI (조회 경로에서만, TA 는 빔)
}

// TreeResp : /treedata 응답. 자식 CA 가 더 있으면 Total > Offset + len(Nodes)
type TreeResp struct {
	URI    string     `json:"uri"`
	Total  int        `json:"total"`
	Offset int        `json:"offset"`
	Nodes  []TreeNode `json:"nodes"`
}

// caLeaves : CA 응답에서 이 CA 가 낸 ROA / ASPA 의 URI (거부 포함). ROA 먼저, 각각 이름순
func caLeaves(c *CAResp) []string {
	var roa, asa []string
	for _, ch := range c.Children {
		switch ch.Type {
		case "roa":
			roa = append(roa, ch.URI)
		case "asa":
			asa = append(asa, ch.URI)
		}
	}
	sort.Strings(roa)
	sort.Strings(asa)
	return append(roa, asa...)
}

// caChildren : CA 응답에서 자식 CA 의 URI 만 (라우터 인증서 / mft / crl 은 뺌), 이름순
func caChildren(c *CAResp) []string {
	var l []string
	for _, ch := range c.Children {
		if ch.Type == "cer" && ch.Kind == "CA" {
			l = append(l, ch.URI)
		}
	}
	sort.Strings(l)
	return l
}

func resSummary(r map[string][]any) string {
	var s []string
	for _, k := range [][2]string{{"ipv4", "v4"}, {"ipv6", "v6"}, {"asn", "AS"}} { // 자원 목록의 항목 수 (범위 하나 = 1)
		if n := len(r[k[0]]); n > 0 {
			s = append(s, k[1]+" "+strconv.Itoa(n))
		}
	}
	return strings.Join(s, " · ")
}

const resListMax = 8 // 툴팁에 내용을 다 적는 갈래 (v4 / v6 / AS) 별 항목 수 상한

// listOrCount : "v4 : a, b" (n <= resListMax) 또는 개수만 "v4 1,512" (칸 글자와 같은 꼴, 언어 무관)
func listOrCount(tag string, items []string) string {
	if len(items) == 0 {
		return ""
	}
	if len(items) > resListMax {
		return tag + " " + fmtNum(len(items))
	}
	return tag + " : " + strings.Join(items, ", ")
}

// resText : CA 자원의 툴팁 글 (갈래마다 한 줄)
func resText(r map[string][]any) string {
	var lines []string
	for _, k := range [][2]string{{"ipv4", "v4"}, {"ipv6", "v6"}, {"asn", "AS"}} {
		var items []string
		for _, e := range r[k[0]] {
			items = append(items, fmt.Sprint(e))
		}
		if l := listOrCount(k[1], items); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// toNode : CA 응답 하나 -> 노드
func toNode(c *CAResp) TreeNode {
	label := c.TA
	if c.Kind != "TA" {
		label = c.Repository
		if u, err := url.Parse(c.Repository); err == nil && u.Host != "" {
			label = u.Host
		}
		if label == "" {
			label = path1(c.URI)
		}
	}
	host := label
	if nm := caName(c); nm != "" {
		label = nm // 출처 (from ARIN 등) 포함
	} else if c.Kind != "TA" {
		label += issuerSuffix(c.URI) // 이름이 없어도 출처는 보임 (예 rpki.apnic.net from ARIN)
	}
	return TreeNode{URI: c.URI, Label: label, Host: host, Status: c.Status, Kind: c.Kind, NotAfter: c.NotAfter,
		Kids: len(caChildren(c)), Leaves: len(caLeaves(c)), Res: resSummary(c.Resources), ResText: resText(c.Resources), ROAs: c.Counts["roa valid"]}
}

// path1 : URI 의 마지막 칸 (저장소를 모를 때 이름 대신)
func path1(u string) string {
	if i := strings.LastIndex(u, "/"); i >= 0 {
		return u[i+1:]
	}
	return u
}

// fetchWait : fetchT 인데 해태 보호 상한 (errBusy) 에 걸리면 잠깐씩 기다렸다 다시 (최대 약 8 초).
// 경로 하나에 해태 호출이 수십 번이라 처음 부를 때 상한에 걸리기 쉬움
func fetchWait(path string, out any) error {
	for i := 0; ; i++ {
		_, err := fetchT(path, out, objTTL)
		if !errors.Is(err, errBusy) || i >= 80 {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// objW : chain.go 의 getObj 와 같으나 상한에 걸리면 기다림
func objW(uri string) *Obj {
	var l ObjList
	if err := fetchWait("/api/v1/objects?limit=5&uri="+url.QueryEscape(uri), &l); err != nil {
		return nil
	}
	for i := range l.Objects {
		if l.Objects[i].URI == uri {
			return &l.Objects[i]
		}
	}
	return nil
}

func getCA(u string) *CAResp {
	var c CAResp
	if err := fetchWait("/api/v1/ca?uri="+url.QueryEscape(u), &c); err != nil {
		return nil
	}
	return &c
}

// getNodes : URI 들의 CA (또는 ROA / ASPA) 를 동시에 (최대 6 개씩) 불러 노드로. 못 받은 것은 빼고 순서는 유지.
// ROA / ASPA 는 객체 조회 (/api/v1/objects?uri=, 캐시) 하나로 조회 경로와 같은 모양 (pathNode)
func getNodes(uris []string) []TreeNode {
	out := make([]*TreeNode, len(uris))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, u := range uris {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if strings.HasSuffix(u, ".roa") || strings.HasSuffix(u, ".asa") {
				if o := objW(u); o != nil {
					n := pathNode(o)
					out[i] = &n
				}
			} else if c := getCA(u); c != nil {
				n := toNode(c)
				out[i] = &n
			}
		}(i, u)
	}
	wg.Wait()
	l := make([]TreeNode, 0, len(uris))
	for _, n := range out {
		if n != nil {
			l = append(l, *n)
		}
	}
	return l
}

// treeData : uri 없음 = TA 들, uri 있음 = 그 CA 의 자식 CA + 그 CA 의 ROA / ASPA (offset 부터 treePage 개)
func treeData(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	u := r.URL.Query().Get("uri")
	off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if off < 0 {
		off = 0
	}
	var resp TreeResp
	switch {
	case u == "":
		var st IStatus
		if _, err := fetch("/api/v1/status", &st); err != nil {
			http.Error(w, `{"error":"api"}`, http.StatusBadGateway)
			return
		}
		var l []string
		for _, t := range st.TAs {
			l = append(l, t.URI)
		}
		resp = TreeResp{Total: len(l), Nodes: getNodes(l)}
	case !okURI(u):
		http.Error(w, `{"error":"uri"}`, http.StatusBadRequest)
		return
	default:
		c := getCA(u)
		if c == nil {
			http.Error(w, `{"error":"api"}`, http.StatusBadGateway)
			return
		}
		kids := append(caChildren(c), caLeaves(c)...) // CA 를 다 보인 뒤 ROA / ASPA
		if off > len(kids) {
			off = len(kids)
		}
		end := min(off+treePage, len(kids))
		resp = TreeResp{URI: u, Total: len(kids), Offset: off, Nodes: getNodes(kids[off:end])}
	}
	if resp.Nodes == nil {
		resp.Nodes = []TreeNode{}
	}
	json.NewEncoder(w).Encode(resp)
}

// treeHTML : 화면 틀. 그림은 static/tree.js 가 그림
func treePageHandler(w http.ResponseWriter, r *http.Request) {
	p := newPage(w, r, "tree")
	p.Data = strings.TrimSpace(r.URL.Query().Get("q"))
	render(w, r, p, "tree")
}

// ---- 조회 (IP / prefix / AS) : 그 곳까지의 인증서 경로만 미리 펼쳐서 보여 줌 ----

const treeMaxROA = 20 // 한 번에 그리는 ROA (경로) 수

// PathResp : /treepath 응답. Nodes 는 TA -> ... -> ROA 경로들을 합친 것 (부모가 앞에 나옴)
type PathResp struct {
	Nodes []TreeNode `json:"nodes"`
	Cut   int        `json:"cut"` // 더 있어 못 그린 ROA 수
	Msg   string     `json:"msg,omitempty"`
	Cands []Cand     `json:"cands,omitempty"` // 이름 찾기 : 그리지 않은 다른 후보 (AS)
}

// normQuery : 쉼표 / 공백으로 나눈 토큰 중 "/" 없는 IP 주소는 /32 (/128) 로 바꿔 prefix 로 취급
func normQuery(raw string) string {
	f := strings.FieldsFunc(raw, func(c rune) bool { return c == ' ' || c == ',' || c == '\t' })
	for i, t := range f {
		if a, err := netip.ParseAddr(t); err == nil {
			f[i] = netip.PrefixFrom(a, a.BitLen()).String()
		}
	}
	return strings.Join(f, " ")
}

// treeTargets : 조회어 -> 경로를 그릴 객체 (ROA, AS 만이면 ASPA 도). 못 풀면 오류 문구 키
func treeTargets(q Query) (uris []string, errKey string) {
	seen := map[string]bool{}
	add := func(u string) {
		if u != "" && !seen[u] {
			seen[u] = true
			uris = append(uris, u)
		}
	}
	switch {
	case q.HasPrefix:
		var pr PrefixResp
		if _, err := fetch("/api/v1/prefix/"+q.Prefix.String(), &pr); err != nil {
			return nil, "api_none"
		}
		rows, _ := pickRows(&pr, q.Prefix, "lspec")
		for _, v := range rows { // 이 prefix 를 덮는 (같은 것 포함) VRP
			if n := len(q.ASNs); n > 0 && v.ASN != q.ASNs[n-1] {
				continue
			}
			for _, r := range v.ROAs {
				add(r)
			}
		}
	case len(q.ASNs) > 0:
		for i, asn := range q.ASNs {
			if i == 3 {
				break
			}
			var a ASResp
			if _, err := fetch(fmt.Sprintf("/api/v1/as/%d", asn), &a); err != nil {
				return nil, "api_none"
			}
			for _, v := range a.VRPs {
				for _, r := range v.ROAs {
					add(r)
				}
			}
			var l ObjList // ASPA
			if _, err := fetchT(fmt.Sprintf("/api/v1/objects?type=asa&as=%d&limit=20", asn), &l, objTTL); err == nil {
				for _, o := range l.Objects {
					if o.Type == "asa" && fmt.Sprint(o.Summary.Customer) == fmt.Sprint(asn) {
						add(o.URI)
					}
				}
			}
		}
	default:
		return nil, "bad_token"
	}
	return uris, ""
}

// pathNode : 경로의 객체 하나 -> 노드. CA 는 자식 수까지 (해태 /ca, 캐시), ROA / ASPA 는 객체 요약
func pathNode(o *Obj) TreeNode {
	if o.Type == "cer" {
		if c := getCA(o.URI); c != nil {
			n := toNode(c)
			n.Type, n.Parent = "cer", o.Parent
			return n
		}
	}
	n := TreeNode{URI: o.URI, Status: o.Status, Kind: o.Summary.Kind, NotAfter: o.NotAfter, Type: o.Type, Parent: o.Parent}
	switch o.Type {
	case "roa":
		n.Label, n.Kind = asLabel(o.Summary.ASN), "ROA"
		var ps []string
		for i, p := range o.Summary.Prefixes {
			if i == 2 {
				ps = append(ps, fmt.Sprintf("+%d", len(o.Summary.Prefixes)-2))
				break
			}
			ps = append(ps, p.Prefix)
		}
		n.Res = strings.Join(ps, " ")
		var all []string // 툴팁 : prefix-maxLength
		for _, p := range o.Summary.Prefixes {
			all = append(all, fmt.Sprintf("%s-%d", p.Prefix, p.MaxLength))
		}
		n.ResText = listOrCount("prefix", all)
	case "asa":
		n.Label, n.Kind, n.Res = "ASPA "+asLabel(asInt(o.Summary.Customer)), "ASPA", ""
		var pv []string // 툴팁 : provider AS
		for _, x := range o.Summary.Providers {
			pv = append(pv, fmt.Sprint(x))
		}
		n.ResText = listOrCount("provider", pv)
	default:
		n.Label = path1(o.URI)
	}
	return n
}

// treePath : /treepath?q=...
func treePath(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	d := dict[pickLang(r, conf().Lang)]
	resp := PathResp{Nodes: []TreeNode{}}
	defer func() { json.NewEncoder(w).Encode(&resp) }()
	raw := strings.TrimSpace(r.URL.Query().Get("q"))
	q := parseQuery(normQuery(raw))
	var uris []string
	var ek string
	switch {
	case q.Err != "" && isNameQuery(raw): // IP / prefix / AS 가 아닌 글 = CA 이름 / AS 사업자 이름 (casearch.go)
		uris, resp.Cands, ek = nameTargets(raw)
	case q.Err != "":
		resp.Msg = d[q.Err] + " : " + q.BadToken
		return
	default:
		uris, ek = treeTargets(q)
	}
	if ek != "" {
		resp.Msg = d[ek]
		return
	}
	if len(uris) == 0 {
		resp.Msg = d["tree_none"]
		return
	}
	if len(uris) > treeMaxROA {
		resp.Cut, uris = len(uris)-treeMaxROA, uris[:treeMaxROA]
	}
	chains := make([][]*Obj, len(uris)) // 대상 -> 부모 순
	var wg sync.WaitGroup
	for i, u := range uris {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for x := u; x != "" && len(chains[i]) < chainMax; {
				o := objW(x)
				if o == nil {
					break
				}
				chains[i] = append(chains[i], o)
				x = o.Parent
			}
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	var objs []*Obj // 부모가 앞에 오게 TA 쪽부터
	for _, c := range chains {
		for j := len(c) - 1; j >= 0; j-- {
			if !seen[c[j].URI] {
				seen[c[j].URI] = true
				objs = append(objs, c[j])
			}
		}
	}
	resp.Nodes = make([]TreeNode, len(objs))
	for i, o := range objs {
		wg.Add(1)
		go func() { defer wg.Done(); resp.Nodes[i] = pathNode(o) }()
	}
	wg.Wait()
	if len(objs) == 0 {
		resp.Msg = d["tree_none"]
	}
}

// asLabel : "AS13335" 또는 이름표가 있으면 "AS13335 Cloudflare"
func asLabel(asn int) string {
	if n := asName(uint64(asn)); n != "" {
		return fmt.Sprintf("AS%d %s", asn, n)
	}
	return fmt.Sprintf("AS%d", asn)
}

func asInt(v any) int {
	n, _ := strconv.Atoi(fmt.Sprint(v))
	return n
}
