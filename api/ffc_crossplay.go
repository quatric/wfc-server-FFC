package api

import (
	"html"
	"net/http"
	"strings"

	"wwfc/common"
	"wwfc/ffcmatch"
	"wwfc/relay"
)

// US-Japan play (owner 2026-12-22: "Make the page"). A friend code is the profile id plus a check part made from the
// game's own code, so each version of the game refuses the other's codes; the converted code is the same player.
//
//	GET /ffc/crossplay        how to join and play across versions, in English and Japanese, with a code converter
//	GET /ffc/jp               the address of the retired patch page: goes to the Japanese half
//	GET /api/ffc/crosscode    ?code=<friend code>: that player's code for the other version
const (
	ffcCodeUS = "VDEE"
	ffcCodeJP = "VDEJ"
)

// crossRegionOpen: cross-region play is on for everyone (the switch is on, the relay runs, no test list). While it is
// off nobody is handed a code: such a battle would connect directly, which the two versions can't do.
var crossRegionOpen = func() bool {
	c := ffcmatch.GetConfig()
	return c.RelayCrossRegion && relay.Default() != nil && len(c.RelayTestProfiles) == 0
}

type ffcCrossCode struct {
	Code string `json:"code"` // for friends on the other version
	From string `json:"from"` // the version the given code belongs to: "us", "jp", or "both" (one code fits both)
}

// ffcOtherVersionCode: ok is false when code is not a friend code of either version. About 1 player in 128 has the same
// check part in both versions; their one code works everywhere ("both").
func ffcOtherVersionCode(code string) (ffcCrossCode, bool) {
	us, isUS := common.FriendCodePID(code, ffcCodeUS)
	jp, isJP := common.FriendCodePID(code, ffcCodeJP)
	switch {
	case isUS && isJP:
		return ffcCrossCode{common.CalcFriendCodeString(us, ffcCodeUS), "both"}, true
	case isUS:
		return ffcCrossCode{common.CalcFriendCodeString(us, ffcCodeJP), "us"}, true
	case isJP:
		return ffcCrossCode{common.CalcFriendCodeString(jp, ffcCodeUS), "jp"}, true
	}
	return ffcCrossCode{}, false
}

func HandleFFCCrossCode(w http.ResponseWriter, r *http.Request) {
	q, err := parseGet(r, w, RoleNone)
	if err != nil {
		return
	}
	if !crossRegionOpen() {
		replyError(w, http.StatusServiceUnavailable, "cross_region_off")
		return
	}
	c, ok := ffcOtherVersionCode(q.Get("code"))
	if !ok {
		replyError(w, http.StatusBadRequest, "invalid_friend_code")
		return
	}
	replyOK(w, c)
}

func HandleFFCCrossplayPage(w http.ResponseWriter, r *http.Request) {
	if !staticPageMethodOK(w, r) {
		return
	}
	page := strings.ReplaceAll(ffcCrossplayHTML, "{{OWNER}}", html.EscapeString(ownerContactName))
	writeStaticPage(w, r, withSourceFooter(page), "default-src 'none'; connect-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'")
}

func HandleFFCJapanRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/ffc/crossplay#ja", http.StatusFound)
}

// Without scripts both languages show, one after the other. The DS menu words in the Japanese half that also stood on the
// patch page went through a native review (batch 65): 「Wi-Fiコネクション設定」「DNS自動取得」「いいえ」「プライマリーDNS」.
const ffcCrossplayHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>US-Japan play - Fossil Fighters: Champions / スーパーカセキホリダー</title>
<style>` + ffcInfoCSS + `
nav{display:flex;gap:8px;margin:0 0 12px}nav a{flex:1;text-align:center;padding:11px 8px;border:1px solid var(--line);border-radius:6px;text-decoration:none}
nav a.on{background:var(--acc);color:#fff;border-color:var(--acc)}
.box{border:1px solid var(--line);border-radius:8px;padding:12px;margin:12px 0}
.big{font-size:20px;font-weight:600;font-variant-numeric:tabular-nums}
.box h2{font-size:15px;margin:0 0 4px}ol{padding-left:20px}li{margin:4px 0}button{min-height:44px}[hidden]{display:none}
</style></head><body>
<nav><a href="#en" id="n-en" lang="en">English</a><a href="#ja" id="n-ja" lang="ja">日本語</a></nav>

<div class="box">
<h2><span data-l="en">Get a code for friends with the other game</span><span data-l="ja" lang="ja">別バージョンの友だち用コードを作成</span></h2>
<p data-l="en">You have Fossil Fighters: Champions and your friend has the Japanese game (Super Kaseki Horider), or the other way around?
Give them <b>this code instead</b> of your normal one. Your own code stays the same.</p>
<p data-l="ja" lang="ja">日本版「スーパーカセキホリダー」と海外版「Fossil Fighters: Champions」の友だちどうしで遊ぶ場合は、<b>ここで変換したコード</b>を教えてください。ご自身のコードは変わりません。</p>
<label for="fc"><span data-l="en">Your own friend code, as your game shows it</span><span data-l="ja" lang="ja">あなたの「ともだちコード」（ゲームに表示されているもの）</span></label>
<input id="fc" inputmode="numeric" placeholder="123456 789012" autocomplete="off">
<button id="go" type="button"><span data-l="en">Convert</span><span data-l="ja" lang="ja"> 変換する</span></button>
<div id="out" aria-live="polite"></div>
</div>

<div data-l="en" id="en" lang="en">
<h1>Play with friends in Japan</h1>
<p>Fossil Fighters: Champions and the Japanese game (Super Kaseki Horider) can battle each other here. You don't change
your game or your name. This is new, so tell {{OWNER}} on Discord if a battle doesn't work.</p>
<h2>Friend battles</h2>
<ol><li>Both of you connect to this server once.</li>
<li>Each of you converts your own friend code above.</li>
<li>Send each other the <b>converted</b> codes. The game says a normal code from the other version is wrong.</li>
<li>Both of you add the code you got, then both go online.</li>
<li>Start a friend battle as usual.</li></ol>
<h2>Battle with Anyone</h2>
<p>No code needed. Players of both versions meet when they search at the same time.</p>
<h2>First time here?</h2>
<ol><li>Play the story until multiplayer is unlocked.</li>
<li>Your Wi-Fi must be open or WEP. WPA doesn't work.</li>
<li>DS: open Nintendo Wi-Fi Connection Settings in the game. DSi or 3DS: use the console's own internet settings (on a 3DS,
Nintendo DS Connections).</li>
<li>Set Auto-obtain DNS to No, and both DNS boxes to <b>066.042.113.101</b>.</li>
<li>Save and test the connection.</li></ol>
<p>Error 60000? Don't erase anything: use the <a href="/ffc/restore_fc">restore page</a>.
Other errors: <a href="/ffc/errors">error codes</a>.</p>
</div>

<div data-l="ja" id="ja" lang="ja">
<h1>海外のプレイヤーと対戦する</h1>
<p>このサーバーでは、「スーパーカセキホリダー」と海外版「Fossil Fighters: Champions」で対戦できます。ソフトの改造も、名前の変更も必要ありません。始まったばかりの機能なので、うまく対戦できないときは Discord で {{OWNER}} までお知らせください。</p>
<h2>はじめての方（接続方法）</h2>
<ol><li>対戦モードが使えるところまで、ストーリーを進めてください。</li>
<li>Wi-Fi は「セキュリティなし」か「WEP」のみ対応です。WPA では接続できません。</li>
<li>DS・DS Lite は、ゲーム内の「Wi-Fiコネクション設定」を開きます。DSi・3DS は、本体のインターネット設定で DS ソフト用の接続先を設定します。</li>
<li>「DNS自動取得」を「いいえ」にし、「プライマリーDNS」と「セカンダリーDNS」の両方に <b>066.042.113.101</b> を入力します。</li>
<li>保存して、接続テストをしてください。</li></ol>
<h2>エラー 60000 が発生したら</h2>
<p>セーブデータは消さないでください。以前の「ともだちコード」をそのまま使えます。</p>
<ol><li><a href="/ffc/restore_fc#ja">復旧ページ</a>を開きます。最初の接続から 24 時間以内に、対戦する前に行ってください。</li>
<li>上の欄に、以前の「ともだちコード」（12 けた）を入力します。</li>
<li>下の欄に、ゲーム内の名前を表示されているとおりに入力します。英字は全角でも半角でもかまいません。</li>
<li>「ともだちコードを復旧する」を押し、完了したらもう一度ゲームから接続してください。</li></ol>
<h2>海外の友だちと対戦する</h2>
<ol><li>おたがいに、このサーバーへ一度接続します。</li>
<li>それぞれ、自分の「ともだちコード」をこのページの上の欄で変換します。</li>
<li><b>変換したコード</b>を教え合います。元のコードのままでは、相手のゲームに登録できません。</li>
<li>おたがいに、もらったコードを登録してから接続します。</li>
<li>いつもどおり「ともだちと Wi-Fi たいせん」で対戦できます。</li></ol>
<h2>だれとでも Wi-Fi たいせん</h2>
<p>コードは必要ありません。同じ時間に相手を探していれば、海外のプレイヤーともつながります。</p>
</div>
<script>
(function(){
var T={en:{us:"Give this to friends with the Japanese game:",jp:"Give this to friends with the US game:",
both:"Your code works in both versions. Give this to everyone:",bad:"That isn't a valid friend code. Check all 12 digits.",
off:"US-Japan play is switched off right now.",err:"The server didn't answer. Try again in a minute."},
ja:{us:"日本版の友だちに教えるコード：",jp:"海外版の友だちに教えるコード：",both:"このコードは日本版・海外版の両方で使えます：",
bad:"正しい「ともだちコード」ではありません。12 けたすべてを確認してください。",off:"現在、海外版との対戦は停止しています。",
err:"サーバーから応答がありません。少し待ってから、もう一度お試しください。"}};
var fc=document.getElementById("fc"),out=document.getElementById("out"),lang="en";
function show(){
 var h=location.hash;
 lang=h==="#ja"?"ja":h==="#en"?"en":/^ja/.test(navigator.language||"")?"ja":"en";
 document.documentElement.lang=lang;
 document.querySelectorAll("[data-l]").forEach(function(e){e.hidden=e.getAttribute("data-l")!==lang});
 ["en","ja"].forEach(function(l){document.getElementById("n-"+l).className=l===lang?"on":""});
 out.textContent="";window.scrollTo(0,0);
}
function say(cls,text,code){
 out.className=cls;out.textContent=text;
 if(code){var d=document.createElement("div");d.className="big";d.textContent=code;out.appendChild(d)}
}
function go(){
 fetch("/api/ffc/crosscode?code="+encodeURIComponent(fc.value)).then(function(r){return r.json()}).then(function(d){
  var t=T[lang];
  if(d.code&&t[d.from]){var n=String(d.code).replace(/[^0-9]/g,"");say("ok",t[d.from],n.slice(0,6)+" "+n.slice(6))}
  else say("err",d.error==="cross_region_off"?t.off:d.error==="invalid_friend_code"?t.bad:t.err);
 }).catch(function(){say("err",T[lang].err)});
}
document.getElementById("go").addEventListener("click",go);
fc.addEventListener("keydown",function(e){if(e.key==="Enter")go()});
window.addEventListener("hashchange",show);show();
})();
</script></body></html>
`
