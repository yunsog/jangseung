package main

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// 전체 목록 (VRP / ASPA / 라우터 키) : 해태 쪽 목록 API (/api/v1/vrps, /aspas, /router-keys) 를 쪽마다 부름.
// 예전에는 /json-delta 전체 (85 MB) 를 메모리에 올려 두었으나, 재시작 때 첫 화면이 늦고 메모리를 써서 바꿈 (0.5.0).
// 응답은 api.go 의 경로별 캐시 (conf().TTL) 에 들어가므로 같은 쪽을 다시 눌러도 해태로 가지 않음.

type VRPRow struct {
	Prefix string
	Max    uint8
	ASN    uint32
}

type AspaRec struct {
	Customer  uint32
	Providers []uint32
	Expires   int64 // 만료 (epoch 초, 0 = 모름)
}

type KeyRec struct {
	ASN     uint32
	SKI     string // 16 진수 40 자 (대문자)
	Pub     string // base64 (SubjectPublicKeyInfo)
	Expires int64  // 만료 (epoch 초, 0 = 모름)
}

// ListMeta : 어느 회차의 목록인지 (화면 위 "serial N · 시각")
type ListMeta struct {
	Serial int
	Time   string
}

// listResp : 쪽 목록 API 응답 (필요한 칸만). 항목은 종류마다 하나만 채워짐
type listResp struct {
	Serial int    `json:"serial"`
	Time   string `json:"generatedTime"`
	Total  int    `json:"total"`
	VRPs   []struct {
		ASN       uint32 `json:"asn"`
		Prefix    string `json:"prefix"`
		MaxLength int    `json:"maxLength"`
	} `json:"vrps"`
	ASPAs []struct {
		Customer  uint32   `json:"customer"`
		Providers []uint32 `json:"providers"`
		Expires   int64    `json:"expires"`
	} `json:"aspas"`
	Keys []struct {
		ASN     uint32 `json:"asn"`
		SKI     string `json:"ski"`
		Pubkey  string `json:"pubkey"`
		Expires int64  `json:"expires"`
	} `json:"keys"`
}

// getList : kind = vrps | aspas | router-keys. 조건은 v 에 (비어 있는 것은 뺌)
func getList(kind string, v url.Values, offset, limit int) (*listResp, error) {
	v.Set("limit", strconv.Itoa(limit))
	v.Set("offset", strconv.Itoa(offset))
	var r listResp
	if _, err := fetch("/api/v1/"+kind+"?"+v.Encode(), &r); err != nil { // Encode 는 키 순서가 고정이라 캐시 키가 안정
		return nil, err
	}
	return &r, nil
}

func asnParam(v url.Values, asn uint32) {
	if asn != 0 {
		v.Set("as", strconv.FormatUint(uint64(asn), 10))
	}
}

// listVRP : AS (0 = 조건 없음) 와 prefix (유효하면) 로 거른 VRP 의 offset 부터 limit 개 + 전체 개수
func listVRP(asn uint32, pf netip.Prefix, hasPrefix bool, mode string, offset, limit int) ([]VRPRow, int, ListMeta, error) {
	v := url.Values{}
	asnParam(v, asn)
	if hasPrefix {
		v.Set("prefix", pf.String())
		v.Set("match", mode) // exact | lspec | mspec | any
	}
	r, err := getList("vrps", v, offset, limit)
	if err != nil {
		return nil, 0, ListMeta{}, err
	}
	rows := make([]VRPRow, 0, len(r.VRPs))
	for _, x := range r.VRPs {
		rows = append(rows, VRPRow{x.Prefix, uint8(x.MaxLength), x.ASN})
	}
	return rows, r.Total, ListMeta{r.Serial, r.Time}, nil
}

// listASPA : AS 가 customer 이거나 provider 인 것 (0 = 전체)
func listASPA(asn uint32, offset, limit int) ([]AspaRec, int, ListMeta, error) {
	v := url.Values{}
	asnParam(v, asn)
	r, err := getList("aspas", v, offset, limit)
	if err != nil {
		return nil, 0, ListMeta{}, err
	}
	rows := make([]AspaRec, 0, len(r.ASPAs))
	for _, x := range r.ASPAs {
		rows = append(rows, AspaRec{x.Customer, x.Providers, x.Expires})
	}
	return rows, r.Total, ListMeta{r.Serial, r.Time}, nil
}

// listKeys : AS (0 = 조건 없음) 와 SKI (16 진수 40 자 전체, 없으면 "") 로 거른 라우터 키
func listKeys(asn uint32, ski string, offset, limit int) ([]KeyRec, int, ListMeta, error) {
	v := url.Values{}
	asnParam(v, asn)
	if ski != "" {
		v.Set("ski", strings.ToUpper(ski))
	}
	r, err := getList("router-keys", v, offset, limit)
	if err != nil {
		return nil, 0, ListMeta{}, err
	}
	rows := make([]KeyRec, 0, len(r.Keys))
	for _, x := range r.Keys {
		rows = append(rows, KeyRec{x.ASN, strings.ToUpper(x.SKI), x.Pubkey, x.Expires})
	}
	return rows, r.Total, ListMeta{r.Serial, r.Time}, nil
}

// ownAspaExpiry : AS 자신의 ASPA 의 만료 (epoch). 목록이 customer 순이라 자기 차례를 지나면 멈춤. 없으면 0
func ownAspaExpiry(asn uint32) int64 {
	for off := 0; off < 20000; off += 1000 {
		rows, total, _, err := listASPA(asn, off, 1000)
		if err != nil {
			return 0
		}
		for _, a := range rows {
			if a.Customer == asn {
				return a.Expires
			}
			if a.Customer > asn {
				return 0
			}
		}
		if off+1000 >= total {
			return 0
		}
	}
	return 0
}
