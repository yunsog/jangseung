package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TA 별 CA / ASPA / 라우터 키 수 (현황 화면 표).
// CA = /api/v1/objects?type=cer&kind=CA&status=valid&ta=<TA>&limit=1 의 total (TA 마다 요청 1 개, TA 인증서 자신은 빠짐).
// 해태 상태 (last_run) 에는 TA 별 수가 VRP (vrps_per_ta) 만 있어서, 목록 API (/api/v1/aspas, /router-keys) 를
// 처음부터 끝까지 읽어 항목의 ta 칸을 셈. ASPA ~4,300 개 = 1000 개씩 5 쪽, 라우터 키 = 1 쪽.
// 해태 serial 이 바뀔 때만 다시 셈 (회차당 한 번). 그 사이에는 기억해 둔 값을 씀.

// taCounts : TA 이름 (소문자) -> 수
type taCounts struct {
	Serial int
	CA     map[string]int
	ASPA   map[string]int
	Keys   map[string]int
}

var (
	taMu   sync.Mutex // 동시에 여러 화면이 와도 한 번만 셈
	taLast *taCounts  // 마지막으로 다 센 것 (없으면 nil)
	taFail time.Time  // 마지막으로 세다가 실패한 때 (30 초 동안은 다시 안 함 = 공개 화면이 해태를 몰아 부르지 않게)
)

// taPage : 목록 API 한 쪽에서 셈에 필요한 칸만
type taPage struct {
	Serial int `json:"serial"`
	Total  int `json:"total"`
	ASPAs  []struct {
		TA string `json:"ta"`
	} `json:"aspas"`
	Keys []struct {
		TA string `json:"ta"`
	} `json:"keys"`
}

// countKind : kind (aspas | router-keys) 전체를 읽어 TA 별로 셈.
// serial 을 넣어 부르므로 도중에 회차가 바뀌면 해태가 409 -> 오류 (다음 화면에서 다시 셈).
// ta 가 빈 항목 (해태 재시작 직후 조회 데이터를 만드는 중) 이 있으면 덜 센 것이므로 오류.
// ASPA 의 ta 는 TA 가 여럿이면 쉼표로 이어져 오고, 그때는 TA 마다 하나씩 셈 (VRP 와 같은 방식)
func countKind(kind string, serial int) (map[string]int, error) {
	const limit = 1000 // 해태 쪽 크기 상한
	m := map[string]int{}
	for off := 0; ; off += limit {
		b, err := httpGet("/api/v1/" + kind + "?limit=" + strconv.Itoa(limit) + "&offset=" + strconv.Itoa(off) + "&serial=" + strconv.Itoa(serial))
		if err != nil {
			return nil, err
		}
		var p taPage
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, err
		}
		tas := make([]string, 0, len(p.ASPAs)+len(p.Keys))
		for _, x := range p.ASPAs {
			tas = append(tas, x.TA)
		}
		for _, x := range p.Keys {
			tas = append(tas, x.TA)
		}
		for _, t := range tas {
			if t == "" {
				return nil, fmt.Errorf("%s: ta 가 아직 비어 있음 (해태 준비 중)", kind)
			}
			for _, one := range strings.Split(t, ",") {
				m[strings.ToLower(strings.TrimSpace(one))]++
			}
		}
		if len(tas) < limit || off+limit >= p.Total {
			return m, nil
		}
	}
}

// countCA : TA 마다 유효한 CA 인증서 수 (목록은 1 개만 받고 total 만 씀).
// 해태 재시작 직후 객체 조회가 503 인 동안은 오류
func countCA(tas []string) (map[string]int, error) {
	m := map[string]int{}
	for _, t := range tas {
		b, err := httpGet("/api/v1/objects?type=cer&kind=CA&status=valid&limit=1&ta=" + url.QueryEscape(t))
		if err != nil {
			return nil, err
		}
		var p struct {
			Total *int `json:"total"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, err
		}
		if p.Total == nil {
			return nil, fmt.Errorf("objects: total 없음 (ta=%s)", t)
		}
		m[t] = *p.Total
	}
	return m, nil
}

// taCountsFor : serial 회차의 TA 별 CA / ASPA / 라우터 키 수. tas = 해태 TA 이름 (소문자, slurm 빼고).
// 셀 수 없으면 nil (화면은 '–')
func taCountsFor(serial int, tas []string) *taCounts {
	taMu.Lock()
	defer taMu.Unlock()
	if taLast != nil && taLast.Serial == serial {
		return taLast
	}
	if time.Since(taFail) < 30*time.Second {
		return nil
	}
	c, err := countCA(tas)
	if err != nil {
		taFail = time.Now()
		return nil
	}
	a, err := countKind("aspas", serial)
	if err != nil {
		taFail = time.Now()
		return nil
	}
	k, err := countKind("router-keys", serial)
	if err != nil {
		taFail = time.Now()
		return nil
	}
	taLast = &taCounts{serial, c, a, k}
	return taLast
}
