package api

import (
	"html"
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
<p>このパッチを当てると、「ともだちと Wi-Fi たいせん」と「だれとでも Wi-Fi たいせん」で、海外版（Fossil Fighters: Champions）の
プレイヤーとも対戦できるようになります。日本のプレイヤーとは、これまでどおり対戦できます。</p>
<div class="box">
<div>ファイル: <code>`)
	b.WriteString(html.EscapeString(p.name))
	b.WriteString(`</code>（`)
	b.WriteString(strconv.FormatInt(p.size, 10))
	b.WriteString(` バイト）</div>
<div>SHA-256: <code>`)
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
	b.WriteString(`<h2>必要なもの</h2>
<p>ご自身でお持ちの「スーパーカセキホリダー」Rev 1（ゲームコード VDEJ）の、改造していない .nds ファイル。
これはゲームではなくパッチなので、それだけでは動きません。`)
	if hasNotes {
		b.WriteString(`元の .nds の SHA-1 は上のリリース情報で確認できます。`)
	}
	b.WriteString(`</p>
<h2>パッチの当て方</h2>
<ul><li>パソコン: xdelta UI や Delta Patcher で、元のファイルに .nds、パッチに上のファイルを選んで適用します。</li>
<li>スマートフォン・タブレット: ブラウザで Rom Patcher JS を開き、.nds とパッチを選んで「Apply patch」を押します。</li>
<li>コマンドライン: <code>xdelta3 -d -s original.nds patch.xdelta patched.nds</code></li></ul>
<p class="mut">チェックサムのエラーが出る場合は、元のファイルが別のバージョンか、すでに改造されています。</p>
<h2>遊び方</h2>
<ul><li>必ず DS モードで起動してください。エミュレーターでは DSi モードにしないでください。</li>
<li>DSi・3DS 本体では、パッチを当てたファイルをフラッシュカートに入れて、DS モードで起動してください。
ゲームカードにはパッチを当てられません。</li>
<li>Wi-Fi 接続設定で DNS を変更してから接続してください。接続先（DNS）はこのページの「リリース情報」またはサーバーの案内をご覧ください。</li>
<li>海外のプレイヤーの名前は、短く省略されて表示されます。</li>
<li>エラーが出たときは <a href="/ffc/errors">エラーコード一覧</a>（英語）をご覧ください。</li></ul>
</body></html>
`)
	return b.String()
}
