package main

// CA 구조도의 이름 찾기 : "KRNIC" 같은 CA 이름, "SK Broadband" / "Cloudflare" 같은 AS 사업자 이름.
//   CA 이름 = 이름표 (names.tsv / ca_names.tsv) 로 이름이 붙는 CA + 직접 운영하는 저장소의 폴더 이름 (delegatedName). 인증서에는 이름이 없고 이름표 규칙이 저장소 URI / 보유 AS 로
//     정해지므로, 해태의 CA 목록 전체 (/api/v1/objects?type=cer&kind=CA, 약 5.6 만, 1000 개씩 약 57 쪽) 를 훑어
//     이름이 붙는 CA 만 색인에 남김 (몇십 개). 시작 30 초 뒤 한 번, 그 뒤 6 시간마다, 이름표를 다시 읽을 때 (reload) 다시 만듦.
//     쪽은 캐시에 넣지 않음 (한 쪽 1.5 MB).
//   AS 이름 = 이름표의 asn 줄 + bgp.tools 이름 (asnames.go). 찾은 AS 는 지금까지의 AS 조회와 같이 그 AS 의 ROA / ASPA 경로를 그림.

import (
	"encoding/json"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type caIdx struct{ Name, URI string }

var (
	caIdxMu  sync.Mutex // 만들기는 한 번에 하나 (찾기가 기다림)
	caIdxVal []caIdx
	caIdxAt  time.Time
)

const caIdxEvery = 6 * time.Hour

// buildCAIndex : 해태 CA 목록을 쪽마다 받아 이름표로 이름이 붙는 것만 남김. TA 는 상태 API 의 tas 에서
func buildCAIndex() ([]caIdx, error) {
	var out []caIdx
	var st IStatus
	if b, err := httpGet("/api/v1/status"); err == nil && json.Unmarshal(b, &st) == nil {
		for _, t := range st.TAs {
			if n := caRuleName(&CAResp{URI: t.URI, Kind: "TA", TA: t.Name}); n != "" {
				out = append(out, caIdx{n, t.URI})
			}
		}
	}
	kids := map[string]int{} // 부모 URI -> 자식 CA 수 (asn 줄은 자식이 많은 중간 CA 에 쓰지 않음)
	var cand []CAResp
	for off := 0; off < 1000000; off += 1000 {
		b, err := httpGet("/api/v1/objects?type=cer&kind=CA&status=valid&limit=1000&offset=" + strconv.Itoa(off))
		if err != nil {
			return nil, err
		}
		var l struct {
			Total   int   `json:"total"`
			Objects []Obj `json:"objects"`
		}
		if err := json.Unmarshal(b, &l); err != nil {
			return nil, err
		}
		for i := range l.Objects {
			o := &l.Objects[i]
			kids[o.Parent]++
			c := CAResp{URI: o.URI, Kind: o.Summary.Kind, TA: o.TA, Repository: o.Summary.Repository, Resources: o.Summary.Resources}
			if caRuleNameK(&c, 0) != "" || delegatedName(c.Repository) != "" { // 자식 수는 목록을 다 본 뒤에 알므로 후보만 남김 (몇백 개)
				cand = append(cand, c)
			}
		}
		if len(l.Objects) == 0 || off+1000 >= l.Total {
			break
		}
	}
	for i := range cand {
		n := caRuleNameK(&cand[i], kids[cand[i].URI])
		if n == "" {
			n = delegatedName(cand[i].Repository) // 직접 운영하는 저장소의 폴더 이름 (names.go)
		}
		if n != "" {
			out = append(out, caIdx{n + issuerSuffix(cand[i].URI), cand[i].URI})
		}
	}
	return out, nil
}

// refreshCAIndex : 다시 만들어 바꿔 끼움. 실패하면 옛 색인을 그대로 둠
func refreshCAIndex() {
	caIdxMu.Lock()
	defer caIdxMu.Unlock()
	t0 := time.Now()
	idx, err := buildCAIndex()
	if err != nil {
		log.Println("CA 이름 색인 만들기 실패 (옛 것 유지) :", err)
		return
	}
	caIdxVal, caIdxAt = idx, time.Now()
	log.Printf("CA 이름 색인 : %d 개 (%.1f 초)", len(idx), time.Since(t0).Seconds())
}

// caIndexLoop : 시작 30 초 뒤 (해태 첫 회차 / 다른 시작 일과 겹치지 않게) 한 번, 그 뒤 6 시간마다
func caIndexLoop() {
	time.Sleep(30 * time.Second)
	for {
		refreshCAIndex()
		time.Sleep(caIdxEvery)
	}
}

// caIndex : 지금 색인. 아직 한 번도 못 만들었으면 지금 만듦 (처음 찾기가 몇 초 기다릴 수 있음)
func caIndex() []caIdx {
	caIdxMu.Lock()
	have := !caIdxAt.IsZero()
	v := caIdxVal
	caIdxMu.Unlock()
	if have {
		return v
	}
	refreshCAIndex()
	caIdxMu.Lock()
	defer caIdxMu.Unlock()
	return caIdxVal
}

// isNameQuery : IP / prefix / AS 로 풀리지 않았고 글자가 들어 있으면 이름 찾기
func isNameQuery(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// Cand : 이름 찾기 후보 (화면에 링크로)
type Cand struct {
	Q     string `json:"q"`
	Label string `json:"label"`
}

const (
	nameMaxCA   = 10 // 그리는 CA 수
	nameMaxAS   = 3  // 그리는 AS 수 (AS 조회와 같음)
	nameMaxCand = 12 // 후보 링크 수
)

// asHit : 이름이 맞은 AS. score 0 = 이름이 똑같음, 1 = 이름이 그 글로 시작, 2 = 이름 안에 있음
type asHit struct {
	asn   uint64
	name  string
	score int
}

func nameScore(name, q string) int {
	n := strings.ToLower(name)
	switch {
	case n == q:
		return 0
	case strings.HasPrefix(n, q):
		return 1
	case strings.Contains(n, q):
		return 2
	}
	return -1
}

// findASByName : 이름표 asn 줄과 bgp.tools 이름 둘 다로 맞춰 봄 (KT 도, Korea Telecom 도 AS4766). 점수는 둘 중 좋은 것,
// 보이는 이름은 이름표 이름 (다르면 "이름표 (bgp.tools)"). 점수 -> AS 번호 순
func findASByName(q string) []asHit {
	rule := map[uint64]string{}
	for _, r := range names() {
		if r.Kind != "asn" {
			continue
		}
		if asn, err := strconv.ParseUint(r.Key, 10, 32); err == nil {
			if _, ok := rule[asn]; !ok { // 위 줄이 이김
				rule[asn] = r.Name
			}
		}
	}
	best := map[uint64]asHit{}
	try := func(asn uint64, name string) {
		s := nameScore(name, q)
		if s < 0 {
			return
		}
		if h, ok := best[asn]; !ok || s < h.score {
			best[asn] = asHit{asn, "", s}
		}
	}
	for asn, n := range rule {
		try(asn, n)
	}
	p := asData.Load()
	if p != nil {
		for asn, in := range *p {
			try(asn, in.Name)
		}
	}
	hits := make([]asHit, 0, len(best))
	for asn, h := range best {
		h.name = rule[asn]
		if p != nil {
			if in, ok := (*p)[asn]; ok {
				switch {
				case h.name == "":
					h.name = in.Name
				case !strings.EqualFold(h.name, in.Name):
					h.name += " (" + in.Name + ")"
				}
			}
		}
		hits = append(hits, h)
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		return hits[i].asn < hits[j].asn
	})
	return hits
}

// nameTargets : 이름 -> 그릴 객체 (CA 인증서 URI, AS 의 ROA / ASPA) + 더 고를 후보.
// CA 이름이 맞으면 그 CA 들, AS 는 이름이 똑같은 것만 (없고 CA 도 없으면 점수 순 앞의 3 개) 그리고 나머지는 후보로
func nameTargets(raw string) (uris []string, cands []Cand, errKey string) {
	q := strings.ToLower(strings.Join(strings.Fields(raw), " "))
	if len([]rune(q)) < 2 {
		return nil, nil, "tree_short"
	}
	seen := map[string]bool{}
	for _, c := range caIndex() {
		if strings.Contains(strings.ToLower(c.Name), q) && !seen[c.URI] && len(uris) < nameMaxCA {
			seen[c.URI] = true
			uris = append(uris, c.URI)
		}
	}
	hits := findASByName(q)
	var draw []int
	for _, h := range hits {
		if h.score == 0 && len(draw) < nameMaxAS {
			draw = append(draw, int(h.asn))
		}
	}
	if len(draw) == 0 && len(uris) == 0 {
		for _, h := range hits {
			if len(draw) == nameMaxAS {
				break
			}
			draw = append(draw, int(h.asn))
		}
	}
	drawn := map[uint64]bool{}
	for _, a := range draw {
		drawn[uint64(a)] = true
	}
	for _, h := range hits {
		if len(cands) == nameMaxCand {
			break
		}
		if !drawn[h.asn] {
			cands = append(cands, Cand{"AS" + strconv.FormatUint(h.asn, 10), "AS" + strconv.FormatUint(h.asn, 10) + " " + h.name})
		}
	}
	if len(draw) > 0 {
		more, ek := treeTargets(Query{ASNs: draw})
		if ek != "" {
			return nil, nil, ek
		}
		for _, u := range more {
			if !seen[u] {
				seen[u] = true
				uris = append(uris, u)
			}
		}
	}
	return uris, cands, ""
}

// caIndexPeek : 지금 있는 색인만 (아직 없으면 nil, 만들지 않음). 탐색기가 "CA 구조도에서 보기" 링크를 붙일지 볼 때 (기다리지 않게)
func caIndexPeek() []caIdx {
	caIdxMu.Lock()
	defer caIdxMu.Unlock()
	return caIdxVal
}

// nameToAS : 탐색기의 이름 입력 (예 "SK Broadband") -> 보여 줄 AS 하나 (이름이 똑같은 것 먼저, 없으면 이름이 그 글로 시작 / 들어 있는 것 중
// AS 번호가 작은 것) + 다른 후보 (최대 12). caHit = 같은 이름의 CA 가 있음 (CA 구조도 링크)
func nameToAS(raw string) (asn int, cands []Cand, caHit bool) {
	q := strings.ToLower(strings.Join(strings.Fields(raw), " "))
	if len([]rune(q)) < 2 {
		return 0, nil, false
	}
	for _, c := range caIndexPeek() {
		if strings.Contains(strings.ToLower(c.Name), q) {
			caHit = true
			break
		}
	}
	hits := findASByName(q)
	if len(hits) == 0 {
		return 0, nil, caHit
	}
	for _, h := range hits[1:] {
		if len(cands) == nameMaxCand {
			break
		}
		a := "AS" + strconv.FormatUint(h.asn, 10)
		cands = append(cands, Cand{a, a + " " + h.name})
	}
	return int(hits[0].asn), cands, caHit
}
