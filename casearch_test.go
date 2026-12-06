package main

import (
	"testing"
)

func TestFindASByName(t *testing.T) {
	m := map[uint64]asInfo{4766: {Name: "Korea Telecom"}, 13335: {Name: "Cloudflare"}, 64500: {Name: "Cloudflare Test"}, 9644: {Name: "SK Telecom"}}
	old := asData.Load()
	asData.Store(&m)
	defer asData.Store(old)
	rules := parseNames("asn\t4766\tKT\n") // names.tsv 의 asn 줄은 11-22 에 지움 -> 시험용 줄
	oldN := curNames.Load()
	curNames.Store(&rules)
	defer curNames.Store(oldN)
	h := findASByName("korea telecom")
	if len(h) != 1 || h[0].asn != 4766 || h[0].score != 0 || h[0].name != "KT (Korea Telecom)" {
		t.Fatalf("%+v", h)
	}
	if h = findASByName("kt"); len(h) == 0 || h[0].asn != 4766 || h[0].score != 0 { // 이름표 이름
		t.Fatalf("%+v", h)
	}
	if h = findASByName("cloudflare"); len(h) != 2 || h[0].asn != 13335 || h[1].score != 1 { // 똑같은 것 먼저, 그다음 시작
		t.Fatalf("%+v", h)
	}
	if isNameQuery("1.1.1.0/24") || !isNameQuery("KRNIC") {
		t.Fatal("isNameQuery")
	}
}
