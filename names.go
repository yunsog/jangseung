package main

// CA / AS 이름표. 인증서에는 기관 이름이 없어 (subject 는 키 해시) 사람이 관리하는 표 (names.tsv) 로 붙임.
// 기본 표는 실행 파일 안, /etc/jangseung/ca_names.tsv 가 있으면 그 줄이 먼저 (SIGHUP = systemctl reload 로 다시 읽음).

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
)

//go:embed names.tsv
var namesDefault string

const namesFile = "/etc/jangseung/ca_names.tsv"

type nameRule struct {
	Kind, Key, Name string
	Max             int // asn : CA 의 AS 개수 상한
}

var curNames atomic.Pointer[[]nameRule]

func parseNames(text string) (rules []nameRule) {
	for _, ln := range strings.Split(text, "\n") {
		if ln = strings.TrimRight(ln, "\r"); ln == "" || ln[0] == '#' {
			continue
		}
		f := strings.Split(ln, "\t")
		if len(f) < 3 {
			continue
		}
		r := nameRule{Kind: f[0], Key: f[1], Name: f[2], Max: 64}
		if len(f) > 3 {
			if n, err := strconv.Atoi(f[3]); err == nil {
				r.Max = n
			}
		}
		rules = append(rules, r)
	}
	return
}

// loadNames : /etc 쪽 줄 + 기본 줄. 읽기 실패해도 기본 줄은 씀
func loadNames() {
	rules := []nameRule{}
	if b, err := os.ReadFile(namesFile); err == nil {
		rules = parseNames(string(b))
		log.Println("이름표 읽음 :", namesFile, len(rules), "줄")
	}
	rules = append(rules, parseNames(namesDefault)...)
	curNames.Store(&rules)
}

func names() []nameRule {
	if p := curNames.Load(); p != nil {
		return *p
	}
	loadNames()
	return *curNames.Load()
}

// asnCount : 자원 목록의 AS 개수 (범위는 펼쳐 셈)
func asnCount(res map[string][]any) int {
	n := 0
	for _, e := range res["asn"] {
		a, b, ok := strings.Cut(asStr(e), "-")
		x, _ := strconv.ParseUint(a, 10, 64)
		y := x
		if ok {
			y, _ = strconv.ParseUint(b, 10, 64)
		}
		n += int(y-x) + 1
	}
	return n
}

func asStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func holdsASN(res map[string][]any, asn uint64) bool {
	for _, e := range res["asn"] {
		a, b, ok := strings.Cut(asStr(e), "-")
		x, _ := strconv.ParseUint(a, 10, 64)
		y := x
		if ok {
			y, _ = strconv.ParseUint(b, 10, 64)
		}
		if x <= asn && asn <= y {
			return true
		}
	}
	return false
}

// caName : CA 하나의 이름 (표에 없으면 ""). 이름이 있으면 출처 (issuer 줄, 예 " from ARIN") 를 뒤에 붙임
func caName(c *CAResp) string {
	if n := caBaseName(c); n != "" {
		return n + issuerSuffix(c.URI)
	}
	return ""
}

// caBaseName : 출처를 붙이기 전 이름
func caBaseName(c *CAResp) string {
	if n := caRuleName(c); n != "" {
		return n
	}
	if n := delegatedName(c.Repository); n != "" {
		return n
	}
	if n := fewASName(c); n != "" {
		return n
	}
	if caNameByASN && c.Kind != "TA" && kidsOf(c) <= asnRuleMaxKids { // 이름표에 없으면 : AS 가 몇 개 안 되고 자식 CA 가 적은 CA = 한 기관의 CA -> 첫 AS 의 이름 (bgp.tools)
		for _, a := range autoASNs(c.Resources, 8) {
			if in, ok := asInfoOf(a); ok {
				return in.Name
			}
		}
	}
	return ""
}

// caNameByASN : CA 이름을 AS 번호로 정할지 (아래 두 방법).
//
//	(1) names.tsv / ca_names.tsv 의 asn 줄 : CA 가 그 AS 를 가지고 AS 개수가 줄의 상한 (기본 64) 이하이면 그 줄의 이름 (파일 위에서 먼저 맞는 줄)
//	(2) bgp.tools : (1) 로 이름이 없고 AS 가 8 개 이하이면 번호 순으로 bgp.tools 이름이 있는 첫 AS 의 이름
//
// 둘 다 자식 CA 가 20 개를 넘는 CA 에는 쓰지 않음.
// 11-22 사용자 : 이 방법이 엉뚱한 이름을 붙임 (여러 기관 AS 를 섞어 가진 CA) -> 끔. 코드는 지울지 나중에 정함.
// 꺼도 ta / repo / repoeq / uri 줄 (APNIC, KRNIC 등) 은 그대로, ROA 칸 / 탐색기의 "AS번호 이름" 표시 (asName) 와 AS 이름 찾기도 그대로
var caNameByASN = false

// asnRuleMaxKids : asn 줄을 적용하는 CA 의 자식 CA 수 상한. RIR 의 중간 CA 는 회원들의 AS 를 몇 개씩 낱개로 가져
// AS 개수만으로는 기관 CA 처럼 보임 (예 APNIC 980652E0.../dAFlqA0Q...cer : AS 18 개 중 3491 이 있어 "PCCW Global" 로 잡혔음,
// 자식 CA 1,275 개). 기관 자체의 CA 는 자식 CA 가 거의 없음
const asnRuleMaxKids = 20

// kidsOf : CA 응답의 자식 CA 수 (목록이 잘렸으면 많다고 봄)
func kidsOf(c *CAResp) int {
	if c.ChildrenTruncated {
		return 1 << 30
	}
	return len(caChildren(c))
}

// caRuleName : 이름표 (names.tsv / ca_names.tsv) 의 줄로만 정한 이름. 자식 CA 수는 CA 응답에서
func caRuleName(c *CAResp) string { return caRuleNameK(c, kidsOf(c)) }

// caRuleNameK : caRuleName 과 같되 자식 CA 수를 따로 받음 (CA 이름 찾기 색인은 CA 목록에서 세어 넘김, casearch.go)
func caRuleNameK(c *CAResp, kids int) string {
	cnt := -1
	for _, r := range names() {
		switch r.Kind {
		case "ta":
			if c.Kind == "TA" && c.TA == r.Key {
				return r.Name
			}
		case "uri":
			if c.URI == r.Key {
				return r.Name
			}
		case "repo":
			if c.Kind != "TA" && c.Repository != "" && strings.Contains(c.Repository, r.Key) {
				return r.Name
			}
		case "repoeq":
			if c.Repository == r.Key {
				return r.Name
			}
		case "asn":
			if !caNameByASN {
				continue
			}
			asn, err := strconv.ParseUint(r.Key, 10, 64)
			if err != nil || kids > asnRuleMaxKids || !holdsASN(c.Resources, asn) {
				continue
			}
			if cnt < 0 {
				cnt = asnCount(c.Resources)
			}
			if cnt <= r.Max {
				return r.Name
			}
		}
	}
	return ""
}

// asName : AS 번호의 이름 (ROA 칸 등)
func asName(asn uint64) string {
	k := strconv.FormatUint(asn, 10)
	for _, r := range names() {
		if r.Kind == "asn" && r.Key == k {
			return r.Name
		}
	}
	if in, ok := asInfoOf(asn); ok {
		return in.Name
	}
	return ""
}

// autoASNs : CA 가 가진 AS 번호 (낱개 / 짧은 범위만, 최대 max 개). 개수가 max 를 넘는 CA 는 nil = 한 기관이 아님
func autoASNs(res map[string][]any, max int) []uint64 {
	var out []uint64
	for _, e := range res["asn"] {
		a, b, ok := strings.Cut(asStr(e), "-")
		x, _ := strconv.ParseUint(a, 10, 64)
		y := x
		if ok {
			y, _ = strconv.ParseUint(b, 10, 64)
		}
		if y < x || y-x >= uint64(max) {
			return nil
		}
		for n := x; n <= y; n++ {
			if out = append(out, n); len(out) > max {
				return nil
			}
		}
	}
	return out
}

// asNameTag : AS 이름 (이름표 -> bgp.tools) 을 흐린 글씨로. 이름이 없으면 ""
func asNameTag(n any) string {
	v, err := strconv.ParseUint(fmt.Sprint(n), 10, 32)
	if err != nil {
		return ""
	}
	if nm := asName(v); nm != "" {
		return ` <span class="asn-name">` + esc(nm) + `</span>`
	}
	return ""
}

// asLink : 탐색기로 가는 "AS번호" 링크 + 이름. n 은 숫자 (int / uint32 / any)
func asLink(n any) string {
	return fmt.Sprintf(`<a href="/explorer?q=AS%v">AS%v</a>`, n, n) + asNameTag(n)
}

// ---- delegated CA (회원이 저장소를 직접 운영) 의 이름 : 저장소 주소의 폴더 이름 ----
//
// RIR / NIR 이 대신 운영하는 저장소는 폴더가 uuid 같은 무작위 값이라 기관을 알 수 없음. 그런 호스트는 names.tsv 의 hosted 줄에 적어 둠.
// 그 밖의 호스트는 회원이 직접 운영하는 것 (delegated) 이고, 대부분 Krill 이라 저장소가 rsync://<호스트>/repo/<이름>/<번호>/ 모양.
// 이 <이름> 은 운영자가 정한 글자 (기관 이름인 경우가 많음, 별명일 수도) 를 그대로 보여 줌. 무작위 모양이면 쓰지 않음 (칸에는 호스트).
// names.tsv 의 다른 줄 (repo 등) 에 맞으면 그것이 먼저 (caName 순서).

// reHandle : 저장소 경로에서 repo/<이름>/ 또는 rrdp/<이름>/
var reHandle = regexp.MustCompile(`^rsync://([^/]+)/(?:[^/]+/)*?(?:repo|rrdp)/([^/]+)/`)

// reRandom : 사람이 붙인 이름이 아닌 것 (16 진수 / uuid / rpki_ca_<16 진수>)
var reRandom = regexp.MustCompile(`(?i)^(rpki_ca_)?[0-9a-f-]{6,}$`)

// hostedRepo : 저장소 호스트가 names.tsv 의 hosted 줄 (RIR / NIR / 게시 서비스) 에 있는가
func hostedRepo(host string) bool {
	for _, r := range names() {
		if r.Kind == "hosted" && strings.EqualFold(r.Key, host) {
			return true
		}
	}
	return false
}

// delegatedName : 직접 운영하는 저장소의 폴더 이름. 아니면 ""
func delegatedName(repo string) string {
	m := reHandle.FindStringSubmatch(repo)
	if m == nil || hostedRepo(m[1]) || reRandom.MatchString(m[2]) {
		return ""
	}
	return m[2]
}

// ---- AS 가 몇 개 (1 ~ 10) 인 CA 의 이름 (11-22 사용자 요청, 처음 5 개까지 -> 같은 날 10 개까지) ----
//
// AS 번호가 적은 CA = 그 AS 들을 가진 한 기관의 CA 로 보고 bgp.tools 의 AS 이름에서 공통 부분을 붙임.
// AS 가 하나면 그 이름. 둘 이상이면 (commonName) 아래 순서로 정하고, 다 안 맞으면 이름 없음 (여러 기관을 섞은 CA 일 수 있음).
//   (1) 이름이 모두 같음 (대소문자 / 법인 꼬리말 무시)       예 "Orange Romania S.A." x3 -> "Orange Romania"
//   (2) 앞 단어들이 모두 같음                             예 "Hetzner Online | Hetzner Cloud - Ashburn" -> "Hetzner"
//   (3) 과반이 같은 이름                                  예 "VICTORIAN RAIL TRACK | GPO Box 1681 | VICTORIAN RAIL TRACK"
// 11-22 실측 (자식 CA 20 개 이하) : AS 2 ~ 5 개 5,411 개 중 4,944 개, 6 ~ 10 개 426 개 중 약 380 개에 이름.
// 6 ~ 10 개도 (1) 이 대부분 (282) 이고, 여러 기관이 섞인 CA 는 (1) ~ (3) 어디에도 안 맞아 이름 없음.
// AS 몇 개를 낱개로 가진 RIR 중간 CA 가 있어 자식 CA 가 많은 CA (asnRuleMaxKids 초과) 는 뺌. TA 도 뺌.

// fewASMax : 이름을 붙일 CA 의 AS 개수 상한
const fewASMax = 10

// fewASName : 위 조건에 맞으면 AS 이름 (공통 부분), 아니면 ""
func fewASName(c *CAResp) string {
	if c.Kind == "TA" || kidsOf(c) > asnRuleMaxKids {
		return ""
	}
	asns := autoASNs(c.Resources, fewASMax)
	var ns []string // bgp.tools 에 이름이 있는 AS 의 이름
	for _, a := range asns {
		if in, ok := asInfoOf(a); ok {
			if n := cleanName(in.Name); n != "" {
				ns = append(ns, n)
			}
		}
	}
	if len(asns) == 1 && len(ns) == 1 {
		return ns[0]
	}
	if len(ns) < 2 { // AS 가 여럿인데 이름이 하나뿐이면 나머지가 같은 기관인지 모름
		return ""
	}
	return commonName(ns)
}

// cleanName : 줄바꿈 / 겹친 빈칸을 빈칸 하나로, 법인 꼬리말을 덜어 냄
func cleanName(s string) string {
	return shortName(strings.Join(strings.Fields(s), " "))
}

// wordKey : 단어 비교용 (대소문자, 앞뒤 문장부호 무시)
func wordKey(w string) string {
	return strings.ToLower(strings.Trim(w, `,.-()"'`))
}

// genericWord : 앞 단어 하나만 같을 때 기관 이름으로 보기에는 너무 흔한 단어 ("United Technologies | United Techinologies" -> "United" 를 막음)
var genericWord = map[string]bool{
	"the": true, "pt": true, "cv": true, "my": true, "net": true, "ip": true, "it": true, "isp": true, "as": true,
	"united": true, "china": true, "global": true, "international": true, "national": true, "internet": true,
	"network": true, "networks": true, "telecom": true, "data": true, "cloud": true, "digital": true, "first": true,
	"new": true, "hong": true, "south": true, "north": true, "east": true, "west": true, "asia": true, "korea": true,
	"japan": true, "taiwan": true, "university": true, "bank": true, "city": true, "online": true, "web": true, "tele": true,
}

// commonName : 이름 여럿 (둘 이상, cleanName 한 것) 의 공통 이름. 없으면 ""
func commonName(ns []string) string {
	same := true
	for _, n := range ns[1:] {
		if !strings.EqualFold(n, ns[0]) {
			same = false
			break
		}
	}
	if same {
		return ns[0]
	}
	if p := wordPrefix(ns); p != "" {
		return p
	}
	return majorityName(ns)
}

// wordPrefix : 모든 이름이 같은 단어로 시작하는 부분 (첫 이름의 글자 그대로). 너무 흔한 한 단어뿐이면 ""
func wordPrefix(ns []string) string {
	ws := make([][]string, len(ns))
	short := -1
	for i, n := range ns {
		ws[i] = strings.Fields(n)
		if short < 0 || len(ws[i]) < short {
			short = len(ws[i])
		}
	}
	k := 0 // 같은 단어 수
	for ; k < short; k++ {
		key := wordKey(ws[0][k])
		same := key != ""
		for _, w := range ws[1:] {
			if wordKey(w[k]) != key {
				same = false
				break
			}
		}
		if !same {
			break
		}
	}
	out := ws[0][:k]
	for len(out) > 0 { // 끝에 남은 이어 주는 말 ("-", "&", "of" …) 은 뺌
		switch wordKey(out[len(out)-1]) {
		case "", "&", "and", "of", "the", "for", "de":
			out = out[:len(out)-1]
			continue
		}
		break
	}
	if len(out) == 0 {
		return ""
	}
	if len(out) == 1 && (len(wordKey(out[0])) < 3 || genericWord[wordKey(out[0])]) {
		return ""
	}
	p := strings.Join(out, " ")
	if i := strings.LastIndex(p, "("); i > 0 && strings.Count(p, "(") > strings.Count(p, ")") { // 괄호가 안 닫힘 (bgp.tools 이름이 잘림) -> 괄호 앞까지
		p = p[:i]
	}
	return shortName(strings.TrimRight(p, " ,-(&"))
}

// majorityName : 절반을 넘는 이름이 같으면 그 이름 (처음 나온 글자 그대로), 아니면 ""
func majorityName(ns []string) string {
	cnt := map[string]int{}
	for _, n := range ns {
		k := strings.ToLower(n)
		if cnt[k]++; cnt[k]*2 > len(ns) {
			for _, m := range ns {
				if strings.ToLower(m) == k {
					return m
				}
			}
		}
	}
	return ""
}

// ---- 출처 (issuer 줄, 11-22 사용자 요청) ----
//
// APNIC 은 자원의 출처 (APNIC 자체 / ARIN / RIPE / AFRINIC / LACNIC 에서 넘어온 주소) 마다 중간 CA 를 두고, 회원과 NIR 은
// 출처마다 CA 를 하나씩 받음 (KRNIC 4 개, JPNIC 4 개 …). 그 CA 인증서는 출처별 중간 CA 의 폴더에 게시되므로
// CA 인증서 URI 가 그 폴더로 시작하면 이름 뒤에 출처를 붙임 (예 "KRNIC from ARIN"). 폴더는 2012-10-23 부터 그대로.
// JPNIC 처럼 출처별 CA 가 저장소 하나를 같이 쓰는 곳도 이 방법이면 구분됨.

// issuerSuffix : names.tsv 의 issuer 줄 (키 = CA 인증서 URI 의 앞부분) 에 맞으면 " " + 그 글, 아니면 ""
func issuerSuffix(uri string) string {
	for _, r := range names() {
		if r.Kind == "issuer" && strings.HasPrefix(uri, r.Key) {
			return " " + r.Name
		}
	}
	return ""
}
