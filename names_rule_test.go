package main

import "testing"

// RIR 중간 CA (자식 CA 많음) 는 AS 몇 개를 가져도 asn 줄 이름을 받지 않음
func TestASNRuleKids(t *testing.T) {
	caNameByASN = true // 꺼 둔 방법도 시험은 계속 (지울지 나중에 정함)
	defer func() { caNameByASN = false }()
	rules := parseNames("asn\t3491\tPCCW Global\n") // names.tsv 에서 asn 줄은 지웠으므로 (11-22) 시험용 줄을 따로
	old := curNames.Load()
	curNames.Store(&rules)
	defer curNames.Store(old)
	c := &CAResp{URI: "rsync://x/mid.cer", Kind: "CA", Resources: map[string][]any{"asn": {"963", "3491", "4899"}}}
	if n := caRuleNameK(c, 0); n != "PCCW Global" {
		t.Fatalf("자식 없는 CA : %q", n)
	}
	if n := caRuleNameK(c, 1275); n != "" {
		t.Fatalf("자식 많은 중간 CA : %q", n)
	}
	c.ChildrenTruncated = true
	if n := caRuleName(c); n != "" {
		t.Fatalf("자식 목록 잘림 : %q", n)
	}
}

// 끈 상태 (지금 기본) : AS 로는 CA 이름을 붙이지 않고, 저장소 줄 (KRNIC 등) 은 그대로
func TestCANameNoASN(t *testing.T) {
	c := &CAResp{URI: "rsync://x/org.cer", Kind: "CA", Resources: map[string][]any{"asn": {"3491"}}}
	if n := caName(c); n != "" {
		t.Fatalf("AS 로 이름이 붙음 : %q", n)
	}
	c.Repository = "rsync://rpki.apnic.net/member_repository/A9149F3E/0/"
	if n := caName(c); n != "KRNIC" {
		t.Fatalf("저장소 줄 : %q", n)
	}
}

// 직접 운영하는 저장소 (delegated) 의 폴더 이름
func TestDelegatedName(t *testing.T) {
	for repo, want := range map[string]string{
		"rsync://rpki-01.pdxnet.uk/repo/paradoxnetworks/0/":                        "paradoxnetworks",
		"rsync://rpki.roa.net/rrdp/xTom/":                                          "xTom",
		"rsync://rsync.rpki.as205941.org/repo/AS205941/0/":                         "AS205941",
		"rsync://rpki-repo.as207960.net/repo/rpki_ca_014b9208b5464ff1a/0/":         "", // 무작위
		"rsync://r.magellan.ipxo.com/repo/30327b9e-227a-4ebd-825b-3a1b2c3d4e5f/0/": "", // uuid
		"rsync://akane.maru.co.jp/repo/1073c6/0/":                                  "", // 16 진수
		"rsync://rpki-repo.registro.br/repo/nicbr_repo/0/":                         "", // hosted (NIC.br)
		"rsync://rpki.ripe.net/repository/DEFAULT/":                                "",
		"": "",
	} {
		if got := delegatedName(repo); got != want {
			t.Errorf("%s : %q, 기대 %q", repo, got, want)
		}
	}
	// repo 줄이 먼저 : CERNET
	if n := caName(&CAResp{Kind: "CA", Repository: "rsync://rsync.cernet.net/repo/cernet/0/"}); n != "CERNET" {
		t.Errorf("cernet : %q", n)
	}
}

// AS 가 하나뿐인 CA : bgp.tools 이름
func TestSingleASName(t *testing.T) {
	m := map[uint64]asInfo{9318: {Name: "SK Broadband"}, 3491: {Name: "PCCW Global"}}
	old := asData.Load()
	asData.Store(&m)
	defer asData.Store(old)
	ca := func(asn ...any) *CAResp {
		return &CAResp{Kind: "CA", Repository: "rsync://rpki.apnic.net/repository/X/", Resources: map[string][]any{"asn": asn}}
	}
	if n := caName(ca("9318")); n != "SK Broadband" {
		t.Errorf("AS 1 개 : %q", n)
	}
	if n := caName(ca("9318-9318")); n != "SK Broadband" {
		t.Errorf("범위지만 1 개 : %q", n)
	}
	for _, c := range []*CAResp{ca("9318", "3491"), ca("9318-9320"), ca()} {
		if n := caName(c); n != "" {
			t.Errorf("AS 1 개가 아님 %v : %q", c.Resources, n)
		}
	}
	c := ca("9318")
	c.ChildrenTruncated = true // 자식 CA 많음 (중간 CA)
	if n := caName(c); n != "" {
		t.Errorf("중간 CA : %q", n)
	}
	c = ca("9318")
	c.Kind = "TA"
	if n := caName(c); n != "" {
		t.Errorf("TA : %q", n)
	}
	// 직접 운영 저장소는 폴더 이름이 먼저
	c = ca("9318")
	c.Repository = "rsync://rpki-01.pdxnet.uk/repo/paradoxnetworks/0/"
	if n := caName(c); n != "paradoxnetworks" {
		t.Errorf("폴더 이름 먼저 : %q", n)
	}
}

// 출처 (issuer 줄) : APNIC 의 출처별 중간 CA 폴더에 게시된 CA 는 이름 뒤에 출처. 저장소 폴더와 상관없음 (JPNIC 처럼 같이 써도 구분)
func TestIssuerSuffix(t *testing.T) {
	const ap = "rsync://rpki.apnic.net/repository/"
	for _, c := range []struct{ uri, repo, want string }{
		{ap + "B527EF581D6611E2BB468F7C72FD1FF2/x.cer", "rsync://rpki.apnic.net/member_repository/A9149F3E/AC52/", "KRNIC"}, // APNIC 자체 출처
		{ap + "B3A24F201D6611E28AC8837C72FD1FF2/x.cer", "rsync://rpki.apnic.net/member_repository/A9149F3E/9A85/", "KRNIC from ARIN"},
		{ap + "B322A5F41D6611E2A3F27F7C72FD1FF2/x.cer", "rsync://rpki.apnic.net/member_repository/A9149F3E/BFEB/", "KRNIC from RIPE"},
		{ap + "B41FE6101D6611E2A62F877C72FD1FF2/x.cer", "rsync://rpki.apnic.net/member_repository/A9149F3E/8871/", "KRNIC from AFRINIC"},
		{ap + "B3A24F201D6611E28AC8837C72FD1FF2/y.cer", "rsync://rpki-repository.nic.ad.jp/ap/A91A73810000/", "JPNIC from ARIN"},
		{ap + "B4A1BEA61D6611E2B2CD8B7C72FD1FF2/y.cer", "rsync://rpki-repository.nic.ad.jp/ap/A91A73810000/", "JPNIC from LACNIC"},
	} {
		if n := caName(&CAResp{URI: c.uri, Kind: "CA", Repository: c.repo}); n != c.want {
			t.Errorf("%s : %q, 기대 %q", c.uri[len(ap):len(ap)+8], n, c.want)
		}
	}
	// 이름이 없는 CA 도 칸에는 출처가 붙음 (호스트 + 출처)
	n := toNode(&CAResp{URI: ap + "B3A24F201D6611E28AC8837C72FD1FF2/z.cer", Kind: "CA", Repository: "rsync://rpki.apnic.net/member_repository/X/Y/"})
	if n.Label != "rpki.apnic.net from ARIN" {
		t.Errorf("이름 없는 CA : %q", n.Label)
	}
}

// AS 가 몇 개인 CA : bgp.tools 이름의 공통 부분
func TestCommonName(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"Orange Romania", "orange romania"}, "Orange Romania"},                                                                                            // (1) 같음
		{[]string{"Hetzner Online", "Hetzner Cloud - Ashburn", "Hetzner Cloud - Singapore"}, "Hetzner"},                                                             // (2) 앞 단어
		{[]string{"Telefonica Germany (o2)", "Telefonica Germany GmbH & Co.OHG"}, "Telefonica Germany"},                                                             // (2)
		{[]string{"Zhejiang WuLian Network Technology Co.,Ltd. HongKong SAR", "Zhejiang WuLian Network Technology Co.,Ltd."}, "Zhejiang WuLian Network Technology"}, // (2) + 꼬리말
		{[]string{"UK Home Office (The Secretary of State for the Home D...", "UK Home Office (The Secretary of State for the Home Department)"}, "UK Home Office"}, // 안 닫힌 괄호
		{[]string{"VICTORIAN RAIL TRACK", "GPO Box 1681", "VICTORIAN RAIL TRACK"}, "VICTORIAN RAIL TRACK"},                                                          // (3) 과반
		{[]string{"United Techinologies", "United Technologies"}, ""},                                                                                               // 흔한 한 단어
		{[]string{"China Telecom", "China Mobile"}, ""},
		{[]string{"Taiwan Network Information Center", "Taiwan IPv6 Development Program", "Taiwan Network Information center"}, "Taiwan Network Information Center"}, // 흔한 단어 -> 과반                                                                                                             // 흔한 한 단어
		{[]string{"Red Data Pvt", "Uber Technologies"}, ""},                                                                                                          // 공통점 없음
		{[]string{"A", "B", "A", "B"}, ""}, // 반반 = 과반 아님
	} {
		if got := commonName(c.in); got != c.want {
			t.Errorf("%q : %q, 기대 %q", c.in, got, c.want)
		}
	}
}

// AS 2 ~ 10 개인 CA 이름 (fewASName) : 이름이 하나뿐 / AS 11 개 이상 / 자식 많음 / TA 는 이름 없음
func TestFewASName(t *testing.T) {
	m := map[uint64]asInfo{64496: {Name: "Example Net, Inc."}, 64497: {Name: "Example Net Backbone"}, 64498: {Name: "Example Net"}}
	old := asData.Load()
	asData.Store(&m)
	defer asData.Store(old)
	ca := func(asn ...any) *CAResp {
		return &CAResp{URI: "rsync://x/a.cer", Kind: "CA", Resources: map[string][]any{"asn": asn}}
	}
	if n := fewASName(ca("64496", "64497")); n != "Example Net" {
		t.Errorf("둘 : %q", n)
	}
	if n := fewASName(ca("64496-64498")); n != "Example Net" {
		t.Errorf("범위 : %q", n)
	}
	if n := fewASName(ca("64496")); n != "Example Net" {
		t.Errorf("하나 : %q", n)
	}
	if n := fewASName(ca("64496", "64499")); n != "" { // 64499 는 이름 없음
		t.Errorf("이름 하나뿐 : %q", n)
	}
	if n := fewASName(ca("64496-64498", "64500-64505")); n != "Example Net" { // 9 개, 이름 있는 것 3 개가 모두 Example Net
		t.Errorf("AS 9 개 : %q", n)
	}
	if n := fewASName(ca("64496-64506")); n != "" {
		t.Errorf("AS 11 개 : %q", n)
	}
	c := ca("64496", "64497")
	c.ChildrenTruncated = true
	if n := fewASName(c); n != "" {
		t.Errorf("자식 많음 : %q", n)
	}
	c = ca("64496", "64497")
	c.Kind = "TA"
	if n := fewASName(c); n != "" {
		t.Errorf("TA : %q", n)
	}
}
