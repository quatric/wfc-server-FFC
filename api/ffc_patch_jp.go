package api

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// Texts of the Japanese slot's error answers (plain text; the US slot keeps net/http's English ones).
const (
	ffcPatchJP404 = "ページが見つかりません。"
	ffcPatchJP429 = "アクセスが集中しています。しばらくしてから、もう一度お試しください。"
)

// ffcPatchJPPageHTML is the separate Japanese page /ffc/jp (ffc_patch.go, slot ffcPatchJP): the cross-play patch for the
// Japanese game. Every visible text is Japanese (the footer too: sourceFooterHTMLJa); tool names stay as they are. It
// does not link the US page. The base ROM checksum and the server's DNS are not written here: they come from the
// slot's notes.txt (shown escaped under 「リリース情報」), so a new release only changes the data folder.
func ffcPatchJPPageHTML(p ffcPatchFile, fileURL string) string {
	hasNotes := strings.TrimSpace(p.notes) != ""
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>スーパーカセキホリダー 日米クロスプレイパッチ</title>
<style>
:root{--bg:#fff;--fg:#1b1b1b;--mut:#666;--line:#ddd;--acc:#2a7a3b}
@media (prefers-color-scheme:dark){:root{--bg:#16181c;--fg:#eee;--mut:#9a9a9a;--line:#333;--acc:#5fc46f}}
body{margin:0;padding:16px;background:var(--bg);color:var(--fg);font:14px/1.6 system-ui,sans-serif;max-width:560px}
h1{font-size:17px;margin:0 0 8px}h2{font-size:14px;margin:18px 0 4px}
p,li{font-size:13px}.mut{color:var(--mut)}
code,pre{font:12px/1.4 ui-monospace,monospace;word-break:break-all;white-space:pre-wrap}
.box{border:1px solid var(--line);border-radius:8px;padding:10px 12px;margin:10px 0}
a.btn{display:inline-block;margin-top:6px;padding:8px 16px;border-radius:6px;background:var(--acc);color:#fff;text-decoration:none}
</style></head><body>
<h1>スーパーカセキホリダー 日米クロスプレイパッチ</h1>
<p>このパッチを当てると、「ともだちと Wi-Fi たいせん」や「だれとでも Wi-Fi たいせん」で、海外版（北米版「Fossil Fighters: Champions」）のプレイヤーとも対戦できるようになります。もちろん、これまでどおり日本版どうしの対戦も楽しめます。</p>
<div class="box">
<div>ファイル：<code>`)
	b.WriteString(html.EscapeString(p.name))
	b.WriteString(`</code>（`)
	b.WriteString(ffcCommaInt(p.size))
	b.WriteString(` バイト）</div>
<div>SHA-256：<code>`)
	b.WriteString(p.sum)
	b.WriteString(`</code></div>
<a class="btn" href="`)
	b.WriteString(html.EscapeString(fileURL))
	b.WriteString(`" download>パッチをダウンロード</a>
</div>
`)
	if hasNotes {
		b.WriteString(`<div class="box"><div class="mut">リリース情報</div><pre>`)
		b.WriteString(html.EscapeString(p.notes))
		b.WriteString("</pre></div>\n")
	}
	// Batch 66 (owner): each device's patcher is a link (Delta Patcher, UniPatcher, Rom Patcher JS).
	// Batch 65 (owner: a Japanese review of this page: no repeats with the release box, 未改造 throughout, shorter and
	// friendlier lines with a lead word per bullet, the DNS address in the setup step, a hint when it won't connect).
	// The DS menu names stay exactly as the DS shows them (「DNS自動取得」→「いいえ」) so players can find them.
	b.WriteString(`<h2>必要なもの</h2>
<p>ご自身のソフトから吸い出した、未改造の「スーパーカセキホリダー」Rev 1（ゲームコード VDEJ の .nds ファイル）をご用意ください。パッチ単体では遊べません（ゲーム本体は同梱されていません）。`)
	if hasNotes {
		b.WriteString(`吸い出したあとは、上のリリース情報の SHA-1 と一致するか確認しておくと安心です。`)
	}
	b.WriteString(`</p>
<h2>パッチの当て方</h2>
<ul><li><b>パソコン：</b><a href="https://github.com/marco-calautti/DeltaPatcher/releases" target="_blank" rel="noopener noreferrer">Delta Patcher</a> や xdelta UI で、元の ROM とダウンロードしたパッチを選んで適用します。</li>
<li><b>Android：</b>Google Play の <a href="https://play.google.com/store/apps/details?id=org.emunix.unipatcher" target="_blank" rel="noopener noreferrer">UniPatcher</a> で、元の ROM とパッチを選んで適用します。</li>
<li><b>iPhone・iPad：</b>アプリは不要です。Safari で <a href="https://www.marcrobledo.com/RomPatcher.js/" target="_blank" rel="noopener noreferrer">Rom Patcher JS</a> を開き、元の ROM とパッチを選んで「Apply patch」を押します。</li>
<li><b>コマンドライン：</b><code>xdelta3 -d -s original.nds patch.xdelta patched.nds</code></li></ul>
<p class="mut">※チェックサムのエラーが出る場合は、別バージョンか、すでに改造済みの ROM の可能性があります。</p>
<h2>遊び方</h2>
<ul><li><b>起動モード：</b>必ず DS モードで起動してください（エミュレーターでも DSi モードには対応していません）。</li>
<li><b>実機で遊ぶ場合：</b>パッチを当てた ROM をフラッシュカートに入れて起動してください（市販のゲームカードには直接当てられません）。</li>
<li><b>DNS 設定：</b>「Wi-Fiコネクション設定」で「DNS自動取得」を「いいえ」にし、「プライマリーDNS」に `)
	if dns := ffcNotesDNS(p.notes); dns != "" {
		b.WriteString(`<code>` + html.EscapeString(dns) + `</code>`)
	} else {
		b.WriteString(`このサーバーのアドレス`)
	}
	b.WriteString(` を入力してください。</li>
<li><b>名前の表示：</b>海外のプレイヤーの名前は、日本版で表示できる文字数に合わせて短縮されます。</li>
<li><b>困ったときは：</b>つながらない場合は、DNS の入力と DS モードで起動しているかを確認してください。エラーコードは<a href="/ffc/errors">エラーコード一覧</a>（英語）で調べられます。</li></ul>
</body></html>
`)
	return b.String()
}

// ffcPatcherURLs: the only outside addresses the patch pages link (batch 66): Delta Patcher (PC), UniPatcher
// (Android, Google Play), Rom Patcher JS (iPhone/iPad and any browser). Links only; nothing is loaded from them.
var ffcPatcherURLs = []string{
	"https://github.com/marco-calautti/DeltaPatcher/releases",
	"https://play.google.com/store/apps/details?id=org.emunix.unipatcher",
	"https://www.marcrobledo.com/RomPatcher.js/",
}

// ffcNotesDNS: the server address from a notes.txt line naming the DNS ("プライマリー DNS：66.42.113.101"); "" if none.
func ffcNotesDNS(notes string) string {
	for _, line := range strings.Split(notes, "\n") {
		if !strings.Contains(strings.ToUpper(line), "DNS") {
			continue
		}
		if m := reNotesIPv4.FindString(line); m != "" {
			return m
		}
	}
	return ""
}

var reNotesIPv4 = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)

// ffcCommaInt writes n with thousands separators (352,470), as Japanese pages show byte counts.
func ffcCommaInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	if n < 0 {
		return "-" + ffcCommaInt(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
