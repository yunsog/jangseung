package main

// AS 번호 -> 이름 : bgp.tools 의 asns.csv (asn,name,class,cc) 를 주기적으로 내려받아 메모리에 둠.
// 받은 파일은 StateDirectory (/var/lib/jangseung/asns.csv) 에 남겨, 재시작하거나 내려받기가 실패해도 마지막 것을 씀.
// 이름표 (names.tsv / ca_names.tsv) 의 asn 줄이 이 값보다 먼저 (사람이 고친 이름이 이김).
// 설정 [asnames] : enabled / url / refresh / user_agent / file. 꺼 두면 이름표만 씀.

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type asInfo struct{ Name, Class, CC string }

var asData atomic.Pointer[map[uint64]asInfo]

// parseASNs : asns.csv -> 표. 머리줄 (asn,name,...) 이 아니거나 1000 줄 미만이면 오류 (엉뚱한 내용을 받았을 때 옛 것을 지키려고)
func parseASNs(r io.Reader) (map[uint64]asInfo, error) {
	cr := csv.NewReader(bufio.NewReader(r))
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil || len(head) < 2 || !strings.EqualFold(head[0], "asn") || !strings.EqualFold(head[1], "name") {
		return nil, fmt.Errorf("머리줄이 asn,name,... 이 아님")
	}
	m := map[uint64]asInfo{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(rec) < 2 {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimPrefix(strings.ToUpper(rec[0]), "AS"), 10, 32)
		if err != nil {
			continue
		}
		in := asInfo{Name: shortName(rec[1])}
		if len(rec) > 2 {
			in.Class = rec[2]
		}
		if len(rec) > 3 {
			in.CC = rec[3]
		}
		m[n] = in
	}
	if len(m) < 1000 {
		return nil, fmt.Errorf("줄이 너무 적음 (%d)", len(m))
	}
	return m, nil
}

// shortName : 박스에 들어가게 법인 꼬리말만 덜어 냄 ("Cloudflare, Inc." -> "Cloudflare")
func shortName(s string) string {
	s = strings.TrimSpace(s)
	for _, suf := range []string{", Inc.", " Inc.", ", Inc", " Inc", ", LLC", " LLC", " Co., Ltd.", " Co.,Ltd.", " Co., Ltd", " Co Ltd", " Co. Ltd.", ", Ltd.", " Ltd.", ", Ltd", " Ltd", " Corporation", " Corp.", " Corp", " GmbH", " S.A.", " AG"} {
		if t := strings.TrimSuffix(s, suf); t != s && t != "" {
			s = t
		}
	}
	return s
}

func loadASFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	m, err := parseASNs(f)
	if err != nil {
		return err
	}
	asData.Store(&m)
	return nil
}

// downloadAS : 내려받아 임시 파일에 쓰고, 읽어 보아 맞으면 바꿔 끼움
func downloadAS(c *Config) error {
	req, err := http.NewRequest("GET", c.ASNamesURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.ASNamesUA)
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	if err := os.MkdirAll(filepath.Dir(c.ASNamesFile), 0o755); err != nil {
		return err
	}
	tmp := c.ASNamesFile + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 64<<20))
	f.Close()
	if err == nil {
		err = loadASFile(tmp) // 맞는 내용일 때만 (틀리면 메모리의 옛 표도 그대로)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, c.ASNamesFile)
}

// asNamesLoop : 시작할 때 저장된 파일을 읽고, 없거나 refresh (기본 하루) 보다 오래됐으면 한 번 내려받음.
// 그 뒤로는 refresh 마다 한 번만 시도. 실패해도 다시 시도하는 것은 다음 주기 (같은 날 재시도 없음).
// 파일은 지우거나 만료시키지 않음 : 몇 주 실패가 이어져도 마지막으로 받은 것을 계속 씀.
func asNamesLoop() {
	first := true
	for {
		c := conf()
		wait := c.ASNamesRefresh
		if c.ASNamesOn {
			if first {
				if err := loadASFile(c.ASNamesFile); err == nil {
					log.Println("AS 이름 읽음 :", c.ASNamesFile, len(*asData.Load()), "개")
				}
			}
			st, err := os.Stat(c.ASNamesFile)
			if err == nil && time.Since(st.ModTime()) < c.ASNamesRefresh {
				wait = c.ASNamesRefresh - time.Since(st.ModTime()) // 아직 신선 : 나이가 찰 때까지 쉼
			} else if err := downloadAS(c); err != nil {
				log.Println("AS 이름 내려받기 실패 (마지막으로 받은 것을 계속 씀, 다음 시도 :", c.ASNamesRefresh, "뒤) :", err)
			} else {
				log.Println("AS 이름 내려받음 :", c.ASNamesURL, len(*asData.Load()), "개")
			}
		}
		first = false
		time.Sleep(wait)
	}
}

// asInfoOf : 내려받은 표에서
func asInfoOf(asn uint64) (asInfo, bool) {
	p := asData.Load()
	if p == nil {
		return asInfo{}, false
	}
	in, ok := (*p)[asn]
	return in, ok
}
