package main

import "testing"

// 해태가 막 시작해 마지막 회차가 비어 있으면 "준비 중", 정상 / 진짜 보류 회차는 그대로 보임
func TestWarming(t *testing.T) {
	var s Status
	if !s.Warming() {
		t.Error("빈 회차는 준비 중이어야 함")
	}
	s.LastRun.Start, s.LastRun.VRPs, s.LastRun.Applied = "2026-11-20T16:07:19+09:00", 1037541, true
	if s.Warming() {
		t.Error("반영된 회차는 준비 중이 아님")
	}
	s.LastRun.Applied = false // 진짜 보류 (VRP 는 있음)
	if s.Warming() {
		t.Error("값이 있는 보류 회차는 그대로 보여야 함")
	}
}

// 인증서 식별 정보 : 값이 없는 것은 줄을 만들지 않음 (TA 는 AKI 가 없음)
func TestCertIDRows(t *testing.T) {
	rows := certIDRows("1EB60", "47E9", "", "a501")
	if len(rows) != 3 || rows[0].K != "Serial" || rows[1].K != "SKI" || rows[2].K != "Public key SHA-256" {
		t.Errorf("rows = %+v", rows)
	}
}

// 공개 화면의 오류 문구에서 서버 내부 경로 / 로컬 DNS 주소를 지움 (원격 주소는 그대로)
func TestScrub(t *testing.T) {
	in := `stat /var/lib/haetae/cache/rsync/x/y.mft: no such file; dial tcp: lookup a.example on 127.0.0.53:53: no such host; dial tcp 192.0.2.1:443: refused`
	want := `stat cache/rsync/x/y.mft: no such file; dial tcp: lookup a.example: no such host; dial tcp 192.0.2.1:443: refused`
	if got := scrub(in); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
