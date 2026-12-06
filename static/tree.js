// CA 인증 구조도 : TA 에서 시작, 노드를 누르면 자식 CA + 그 CA 의 ROA / ASPA 를 /treedata 로 불러 펼침 (처음 한 번만).
// 배치 = 깊이마다 한 층 (같은 층은 부모와 상관없이 한 줄에), 선은 부모 -> 자식 직선.
(function () {
  var box = document.getElementById("catree");
  if (!box) return;
  var src = box.querySelector("a.tsrc").getAttribute("href");  // 서버가 기본 경로 (/rpki) 를 붙여 줌
  var base = src.replace(/treedata$/, "");
  var L = JSON.parse(box.dataset.t);                            // 문구
  var W = 176, H = 70, GX = 14, GY = 62, NS = "http://www.w3.org/2000/svg";
  var seq = 0, root = { id: 0, kids: [], open: true, loaded: false, virt: true };
  var byId = { 0: root };

  function mk(d, parent) {                                       // 해태 노드 -> 화면 노드
    var n = { id: ++seq, d: d, kids: [], open: false, loaded: false, parent: parent };
    byId[n.id] = n;
    return n;
  }
  function load(n, done) {
    var off = n.more ? n.more.offset : 0;
    var u = src + (n.virt ? "?" : "?uri=" + encodeURIComponent(n.d.uri) + "&") + "offset=" + off;
    box.classList.add("busy");
    fetch(u, { credentials: "same-origin" }).then(function (r) { if (!r.ok) throw 0; return r.json(); })
      .then(function (j) {
        n.kids = n.kids.filter(function (k) { return !k.moreOf; });
        var have = {}; n.kids.forEach(function (k) { have[k.d.uri] = 1; });   // 조회 경로로 이미 있는 자식은 중복하지 않음
        j.nodes.forEach(function (d) { if (!have[d.uri]) n.kids.push(mk(d, n)); });
        var got = j.offset + j.nodes.length;
        n.loaded = true; n.open = true; n.more = null;
        if (got < j.total) {                                     // 더 있음 -> "더 보기" 노드
          var m = { id: ++seq, moreOf: n, left: j.total - got, kids: [], parent: n };
          byId[m.id] = m; n.kids.push(m); n.more = { offset: got };
        }
        box.classList.remove("busy"); box.removeAttribute("data-err"); done();
      }).catch(function () { box.classList.remove("busy"); box.setAttribute("data-err", L.err); draw(); });
  }

  // ---- 배치 : 깊이 (TA = 0, 그 아래 CA = 1 …) 마다 한 층. 같은 층은 부모와 상관없이 같은 줄에 놓고,
  // 한 줄에 못 들어가면 줄을 나눔. 가로 위치는 부모 바로 아래에서 줄마다 좌우로 조금 (ZZ) 어긋나게 하되 겹치면 옆으로 밀음. 선은 부모 -> 자식 직선 ----
  var GR = 16;                                                   // 같은 층 안에서 줄 사이 간격
  function levels() {                                            // 층마다 노드 목록 (부모 순서를 따름)
    var lv = [], cur = root.kids.slice();
    while (cur.length) {
      lv.push(cur);
      var nx = [];
      cur.forEach(function (n) { if (n.open) n.kids.forEach(function (k) { nx.push(k); }); });
      cur = nx;
    }
    return lv;
  }
  var ZZ = 30;                                                   // 층 (줄) 마다 좌우로 번갈아 어긋나게 하는 폭 : 부모 -> 자식 선이 조금씩 비스듬해져
                                                                 // 여러 층이 한 세로줄로 이어 붙어 보이지 않음 (11-21 사용자 요청)
  function spread(row, W0, shift) {                              // 한 줄의 x : 부모 아래 (+ shift) 를 원하고, 겹치면 밀고, 끝을 넘으면 되돌림
    var step = W + GX, ideal = row.map(function (n) {
      return n.parent && !n.parent.virt ? n.parent.x - GX / 2 + shift : (W0 - row.length * step) / 2;
    });
    var x = ideal.slice(), i;
    for (i = 0; i < x.length; i++) x[i] = Math.max(x[i], i ? x[i - 1] + step : 0);
    for (i = x.length - 1; i >= 0; i--) x[i] = Math.min(x[i], i < x.length - 1 ? x[i + 1] - step : W0 - step);
    for (i = 0; i < x.length; i++) x[i] = Math.max(x[i], i ? x[i - 1] + step : 0);
    row.forEach(function (n, k) { n.x = x[k] + GX / 2; });
  }
  function layout() {                                            // n.x / n.y 를 채우고 [노드들, 전체 폭, 전체 높이] 를 돌려줌
    var step = W + GX, avail = box.querySelector(".tv").clientWidth || 1100;
    var cols = Math.max(4, Math.floor(avail / step)), W0 = cols * step, y = 10, all = [], k = 0;
    levels().forEach(function (nodes) {
      var rows = Math.ceil(nodes.length / cols), per = Math.ceil(nodes.length / rows);   // 줄 수 / 줄마다 개수 (고르게)
      for (var r = 0; r < rows; r++) {
        var row = nodes.slice(r * per, (r + 1) * per);
        row.forEach(function (n) { n.y = y; all.push(n); });
        spread(row, W0, (k++ % 2 ? -1 : 1) * ZZ);                 // 줄마다 오른쪽 / 왼쪽 번갈아
        y += H + (r < rows - 1 ? GR : GY);
      }
    });
    return [all, W0, y - GY + H - H + 10];
  }
  function el(tag, attr, text) {
    var e = document.createElementNS(NS, tag);
    for (var k in attr) e.setAttribute(k, attr[k]);
    if (text != null) e.textContent = text;
    return e;
  }
  function clip(s, n) { return s.length > n ? s.slice(0, n - 1) + "…" : s; }
  function line(svg, d) { svg.appendChild(el("path", { d: d, "class": "ln" })); }

  function links(svg, all) {                                     // 부모 아래 가운데 -> 자식 위 가운데 직선
    all.forEach(function (n) {
      var p = n.parent;
      if (!p || p.virt) return;
      var x1 = p.x + W / 2, y1 = p.y + H, x2 = n.x + W / 2, y2 = n.y;
      svg.appendChild(el("path", { d: "M" + x1 + " " + y1 + "L" + x2 + " " + y2, "class": "ln", "data-a": p.id, "data-b": n.id }));
    });
  }

  function draw() {
    var lay = layout(), all = lay[0];
    var svg = el("svg", { width: Math.max(lay[1], 300), height: lay[2], "class": "ct" });
    links(svg, all);                                             // 선 먼저 (노드가 위에)
    all.forEach(function (n) {
      var g = el("g", { "class": "nd", "data-id": n.id, transform: "translate(" + n.x + "," + n.y + ")" });
      if (n.moreOf) {
        g.classList.add("more");
        g.appendChild(el("rect", { width: W, height: H, rx: 8 }));
        g.appendChild(el("text", { x: W / 2, y: H / 2 + 5, "class": "c" }, L.more.replace("%d", n.left)));
      } else {
        var d = n.d;
        g.classList.add(d.kind === "TA" ? "ta" : (d.type && d.type !== "cer" ? "leaf" : "ca"), d.status === "valid" ? "ok" : "bad");
        if (n.hl) g.classList.add("hl");
        if (d.type === "roa" || d.type === "asa") g.classList.add(d.type);   // 조회 경로의 끝 (ROA / ASPA) : 바탕색으로 구분
        if (d.kind !== "TA" && !(d.type && d.type !== "cer") && !d.kids) g.classList.add("nokid");   // 자식 CA 가 없는 CA (끝 CA) : 바탕색을 조금 다르게
        g.appendChild(el("title", {}, (d.host && d.host !== d.label ? d.host + "\n" : "") + d.uri + "\n" + (d.rest || d.res) + "\n~ " + d.notAfter));   // rest = 자원 내용 (몇 개 이하일 때), 아니면 개수
        g.appendChild(el("rect", { width: W, height: H, rx: 8 }));
        g.appendChild(el("text", { x: 10, y: 22, "class": "t" }, clip(d.label, 24)));
        g.appendChild(el("text", { x: 10, y: 41, "class": "s" }, (d.kids || d.leaves ? (n.open ? "▾ " : "▸ ") : "") + (d.kids ? d.kids + " CA" : (d.kind || ""))
          + (d.roas ? " · ROA " + d.roas.toLocaleString() : "")));   // 이 CA 가 직접 낸 정상 ROA 수
        if (d.res) g.appendChild(el("text", { x: 10, y: 59, "class": "s" }, clip(d.res, 28)));   // v4 / v6 / AS 항목 수 (ROA 는 prefix)
        var a = el("a", { href: base + (d.type && d.type !== "cer" ? "object" : "ca") + "?uri=" + encodeURIComponent(d.uri) });   // 상세 화면
        a.appendChild(el("text", { x: W - 18, y: 22, "class": "go" }, "↗"));
        g.appendChild(a);
      }
      svg.appendChild(g);
    });
    var old = box.querySelector("svg"); if (old) old.remove();
    box.querySelector(".tv").appendChild(svg);
  }

  // 언어 / 테마 : 화면을 다시 읽지 않고 (펼친 상태 유지) 설정 쿠키만 바꾸고 틀 / 문구만 갈아 끼움
  document.addEventListener("click", function (e) {
    var a = e.target.closest("a.sw"); if (!a) return;
    e.preventDefault(); e.stopImmediatePropagation();
    fetch(a.href, { credentials: "same-origin" }).then(function (r) { return r.text(); }).then(function (h) {
      var doc = new DOMParser().parseFromString(h, "text/html"), de = document.documentElement;
      de.lang = doc.documentElement.lang;
      if (doc.documentElement.dataset.theme) de.dataset.theme = doc.documentElement.dataset.theme; else delete de.dataset.theme;
      var hid = (document.getElementById("nav-int") || {}).hidden;   // 내부 메뉴 보임 여부는 유지
      ["header.top", "main > h3", "main > p.mut", "footer"].forEach(function (q) {
        var o = document.querySelector(q), n = doc.querySelector(q);
        if (o && n) o.innerHTML = n.innerHTML;
      });
      var ni = document.getElementById("nav-int"); if (ni && hid === false) ni.hidden = false;
      document.title = doc.title;
      try { L = JSON.parse(doc.getElementById("catree").dataset.t); } catch (x) {}
      history.replaceState(null, "", a.href); draw();
    }).catch(function () { location.href = a.href; });
  }, true);

  function hot(e, on) {                                          // 노드에 올리면 그 노드와 이어진 선 (부모 / 자식) 을 강조
    var g = e.target.closest && e.target.closest("g.nd"); if (!g) return;
    box.querySelectorAll("path.ln").forEach(function (p) {
      p.classList.toggle("hot", on && (p.dataset.a === g.dataset.id || p.dataset.b === g.dataset.id));
    });
  }
  box.addEventListener("mouseover", function (e) { hot(e, true); });
  box.addEventListener("mouseout", function (e) { hot(e, false); });
  var rz; window.addEventListener("resize", function () { clearTimeout(rz); rz = setTimeout(draw, 150); });

  box.addEventListener("click", function (e) {
    if (e.target.closest("a")) return;
    var g = e.target.closest("g.nd"); if (!g) return;
    var n = byId[g.dataset.id]; if (!n) return;
    if (n.moreOf) { load(n.moreOf, draw); return; }
    if (!n.d.kids && !n.d.leaves) return;                        // 펼칠 것 (자식 CA / ROA / ASPA) 이 없음
    if (!n.loaded && !n.open) { load(n, draw); return; }
    n.open = !n.open; draw();
  });
  function showPath(j) {                                         // 조회 결과 : 경로만 미리 펼침
    var msg = box.querySelector(".tmsg"), m = {};
    msg.textContent = j.msg || (j.cut ? L.cut.replace("%d", j.cut) : "");
    var cb = box.querySelector(".tcand");                       // 이름 찾기 : 그리지 않은 다른 AS 후보를 링크로
    if (cb && j.cands && j.cands.length) {
      cb.textContent = (L.cands || "") + " ";
      j.cands.forEach(function (c, i) {
        var a = document.createElement("a");
        a.href = base + "tree?q=" + encodeURIComponent(c.q);
        a.textContent = c.label;
        if (i) cb.appendChild(document.createTextNode(" · "));
        cb.appendChild(a);
      });
      cb.hidden = false;
    }
    j.nodes.forEach(function (d) {
      var par = (d.parent && m[d.parent]) || root, n = mk(d, par);
      n.hl = true; par.kids.push(n); m[d.uri] = n;
      if (par !== root) par.open = true;                          // 경로 위 CA 는 열린 채 (나머지 자식은 눌러서 불러옴)
    });
    draw();
  }
  if (box.dataset.q) {
    fetch(base + "treepath?q=" + encodeURIComponent(box.dataset.q), { credentials: "same-origin" })
      .then(function (r) { if (!r.ok) throw 0; return r.json(); }).then(showPath)
      .catch(function () { box.setAttribute("data-err", L.err); });
  } else load(root, draw);
})();
