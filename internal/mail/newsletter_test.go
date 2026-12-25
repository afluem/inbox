package mail

import (
	"strings"
	"testing"
)

const resets = `
body, table, td, a { -webkit-text-size-adjust: 100%; -ms-text-size-adjust: 100%; }
table, td { mso-table-lspace: 0pt; mso-table-rspace: 0pt; }
img { -ms-interpolation-mode: bicubic; border: 0; height: auto; line-height: 100%; outline: none; text-decoration: none; }
table td { border-collapse: collapse; }
* { box-sizing: border-box; }
html, body { margin: 0 auto !important; padding: 0 !important; height: 100% !important; width: 100% !important; }
p { display: block; margin: 13px 0; }
a[x-apple-data-detectors] { color: inherit !important; text-decoration: none !important; font-size: inherit !important; font-family: inherit !important; }
*[x-apple-data-detectors], .unstyle-auto-detected-links *, .aBn { border-bottom: 0 !important; cursor: default !important; color: inherit !important; }
#MessageViewBody a { color: inherit; text-decoration: none; font-size: inherit; }
u + #body a { color: inherit; text-decoration: none; }
u ~ div .gmail-hide { display: none; }
u + .body .gmail-blend-screen { background: #000; mix-blend-mode: screen; }
.ExternalClass { width: 100%; }
.ExternalClass, .ExternalClass p, .ExternalClass span, .ExternalClass font, .ExternalClass td, .ExternalClass div { line-height: 100%; }
.ReadMsgBody { width: 100%; }
#outlook a { padding: 0; }
.a6S { display: none !important; opacity: 0.01 !important; }
img.g-img + div { display: none !important; }
div[style*="margin: 16px 0"] { margin: 0 !important; }
`

func TestOrdinaryNewsletters(t *testing.T) {
	t.Parallel()
	const lines = "Winter letter|Three new courses begin in January.|Places are left.|Unsubscribe"
	const page = `<body id="body" class="body"><div class="preheader" style="display:none;max-height:0;overflow:hidden">Three new courses begin in January</div>
<center class="wrapper"><table class="main container" width="600"><tr><td class="hero" bgcolor="#14213d"><h1>Winter letter</h1></td></tr>
<tr><td class="content column"><p>Three new courses begin in January.</p><p class="note"><span>Places are left.</span></p>
<table class="button" role="presentation"><tr><td class="button-td"><a class="button-a" href="https://example.com/join">Join a course</a></td></tr></table></td></tr>
<tr><td class="footer"><a href="https://example.com/u">Unsubscribe</a><img src="https://example.com/o.gif" width="1" height="1" alt=""></td></tr></table></center></body>`
	for name, sheet := range map[string]string{
		"nothing but resets": "",
		"a hybrid layout": `
.button-td, .button-a { transition: all 100ms ease-in; background: #222222; color: #ffffff; }
.button-td:hover, .button-a:hover { background: #555555 !important; border-color: #555555 !important; color: #ffffff !important; }
.footer a { color: #8a8f98; text-decoration: underline; }
.hero h1 { color: #ffffff; font-size: 28px; }
.content p { font-size: 15px; color: #1d2433; margin: 0 0 12px; }
ul li { position: relative; opacity: 1; visibility: visible; display: list-item; }
@media only screen and (min-device-width: 375px) and (max-device-width: 413px) { u ~ div .email-container { min-width: 375px !important; } }
@media screen and (max-width: 600px) {
  .stack-column, .stack-column-center { display: block !important; width: 100% !important; }
  .desktop-only td, .hide-mobile, .note { display: none !important; }
  .hero h1 { font-size: 22px !important; }
}`,
		"mobile and desktop classes": `
.hero h1 { color: #fff } .button td a { background-color: #0a7d4b; color: #fff; }
.show-mobile, .show-mobile td { display: none; mso-hide: all; font-size: 0; max-height: 0; line-height: 0; overflow: hidden; }
@media only screen and (max-width: 480px) {
  .hide-mobile { display: none !important; }
  .show-mobile { display: block !important; max-height: none !important; font-size: 16px !important; line-height: 1.4 !important; overflow: visible !important; }
  table[class=main], td[class~=column] { width: 100% !important; display: block !important; }
  .content p, .footer { font-size: 0.9em !important; }
}
@media only screen and (min-width: 481px) { .column { width: 50% !important; max-width: 50%; } .hero h1 { font-size: 40px; } }`,
		"a column grid": `
.container { max-width: 600px; } .main > tbody > tr > td { padding: 0 25px; }
.hero > h1:first-child { color: #ffffff; } td.button-td a { background: #0b5; color: #fff !important; }
th.expander { visibility: hidden; width: 0; padding: 0 !important; } .spacer td { height: 0; font-size: 0; line-height: 0; }
.hide-for-large { display: none !important; mso-hide: all; overflow: hidden; max-height: 0; font-size: 0; width: 0; line-height: 0; }
.row:last-child, .column:last-child { padding-right: 16px; } .column:nth-child(odd) { background: #f7f7f7; }
tr td:last-child p:last-of-type { margin-bottom: 0; } p:empty, td:empty { display: none; }
@media only screen and (max-width: 596px) {
  table.body table.columns .hide-for-large, .hide-for-large { display: table !important; width: auto !important; max-height: none !important; }
  .show-for-large, table.main .show-for-large { display: none !important; width: 0; mso-hide: all; overflow: hidden; }
}`,
		"dark mode": `
:root { color-scheme: light dark; supported-color-schemes: light dark; --ink: #1d2433; --paper: #ffffff; --accent: #14213d; }
body { background-color: var(--paper); color: var(--ink); } .hero { background-color: var(--accent, #14213d) !important; } .hero h1 { color: var(--on-accent, #ffffff); }
.button-a { background: var(--accent); color: #fff; } .dark-img { display: none; }
@media (prefers-color-scheme: dark) {
  :root { --ink: #f2f2f2; --paper: #111111; } body, .wrapper, .content { background: #111111 !important; }
  .content p, h1, .footer a { color: #ffffff !important; } .light-img { display: none !important; } .dark-img { display: block !important; }
}
[data-ogsc] .content p, [data-ogsc] .footer a { color: #ffffff !important; } [data-ogsb] .content { background-color: #111111 !important; }
[data-ogsc] .light-img { display: none !important; } [data-ogsc] .dark-img { display: block !important; }`,
		"an app shell": `
.preheader, .preview-text, span.preheader { display: none !important; visibility: hidden; opacity: 0; color: transparent; height: 0; width: 0; mso-hide: all; }
#backgroundTable { margin: 0; padding: 0; width: 100% !important; line-height: 100% !important; } .image_fix { display: block; }
h1, h2, h3, h4 { color: black !important; } h1 a, h2 a { color: blue !important; } h1 a:active, h2 a:active { color: red !important; } h1 a:visited { color: purple !important; }
.hero h1, .hero h1 a { color: #fafafa !important; } .button-a { background: #14213d; color: #fafafa }
@media only screen and (max-device-width: 480px) { a[href^="tel"], a[href^="sms"] { text-decoration: none; color: black; pointer-events: none; cursor: default; } }
@media only screen and (-webkit-min-device-pixel-ratio: 2) { .logo { background-size: 120px 40px; } }
@media screen and (-webkit-min-device-pixel-ratio: 0) { .content p { font-family: Lato, Arial, sans-serif; } }
@media all and (-ms-high-contrast: none), (-ms-high-contrast: active) { .content { width: 600px; } .note { display: none } }`,
		"fonts and mistakes": `
@import url(https://fonts.example/css?family=Lato:400,700);
@import url("https://fonts.example/css2?family=Inter&display=swap");
@font-face { font-family: 'Lato'; font-style: normal; src: local('Lato'), url(https://fonts.example/lato.woff2) format('woff2'); }
@-ms-viewport { width: device-width; } @keyframes pulse { 0% { opacity: 0; } 100% { opacity: 1; } }
.hero h1 { color: #FFF; font: normal 700 28px/1.2 'Lato', Arial, sans-serif } .content p { font: 400 15px/1.5 Lato; color: rgba(29, 36, 51, 0.92); }
.button-a { background: -moz-linear-gradient(top, #14213d, #0b1730); background: linear-gradient(180deg, #14213d 0%, #0b1730 100%); color: #ffffff }
.footer a, { display: none } .footer a { color: #99a } td[width=600] { display: none } .content p { font-size: 15 px; colour: #fff; }
.note { *display: none; _height: 0; filter: alpha(opacity=0); }
}
.note { display: none; }
.content { text-align: left; }`,
		"a kinetic one": `
.hero h1 { color: #fff; } .button-a { color: #fff; background: #14213d; } .menu, .menu .item { display: none; max-height: 0; overflow: hidden; }
#toggle:checked ~ .menu { display: block; max-height: 200px; } input.toggle { display: none; } .carousel img:hover { opacity: 0; }
.footer a:link, .footer a:visited { color: #5a6270; } .content :is(p, li) { color: #1d2433; } .content p:not(.lead) { font-size: 15px; } `,
	} {
		got := fromHTML("<html><head><title>Winter letter</title><style type=\"text/css\">"+resets+sheet+"</style></head>"+page+"</html>", "Winter letter")
		if got.veiled || got.hidden {
			t.Errorf("%s: veiled = %v, hidden = %v", name, got.veiled, got.hidden)
		}
		for line := range strings.SplitSeq(lines+"|Join a course", "|") {
			if !strings.Contains(got.text, line) {
				t.Errorf("%s: %q is not in %q", name, line, got.text)
			}
		}
		if len(got.links) != 2 {
			t.Errorf("%s: links = %v", name, got.links)
		}
	}
}

// TestOrdinaryStyles has what newsletters write in their sheets. None of it
// hides a text, and none of it makes the reader say that it may.
func TestOrdinaryStyles(t *testing.T) {
	t.Parallel()
	const hide = ".preheader{display:none!important;visibility:hidden;mso-hide:all;font-size:1px;line-height:1px;max-height:0;max-width:0;opacity:0;overflow:hidden} "
	const body = `<body id="body" class="body"><div class="preheader">Winter letter</div><u></u><div class="email-container"><table class="wrapper"><tr><td class="small-12 columns first"><h1>Winter letter</h1><p>Three courses begin in January.</p><p><a class="btn" href="https://example.com/a">See the courses</a></p><p class="muted">You get this letter once a month. <a href="https://example.com/u">Leave</a></p></td></tr></table></div></body>`
	for name, sheet := range map[string]string{
		"apple links":           "a[x-apple-data-detectors]{color:inherit!important;text-decoration:none!important;font-size:inherit!important} #MessageViewBody a{color:inherit} u + #body a{color:inherit;font-size:inherit}",
		"gmail":                 "u ~ div .email-container{min-width:100vw} .im{color:inherit!important} img.g-img + div{display:none!important} div[style*='margin: 16px 0']{margin:0!important}",
		"outlook dark":          "[data-ogsc] h1{color:#fff!important} [data-ogsb] .wrapper{background:#000!important} :root{color-scheme:light dark;supported-color-schemes:light dark}",
		"dark mode":             "body{background:#fff;color:#222} @media (prefers-color-scheme:dark){body,.wrapper{background:#111!important;color:#eee!important} .btn{background:#fff!important;color:#000!important}}",
		"buttons":               ".btn{background:#0b57d0;color:#fff;padding:12px} .btn:hover{background:#0842a0} a:visited{color:#fff} a:link{color:#0b57d0} a.btn:link{color:#fff}",
		"first cells":           "td.columns:first-child{padding-left:16px} td.columns:last-child{padding-right:16px} p:last-child{margin-bottom:0} tr:nth-child(even){background:#fafafa} h1:first-child{margin-top:0;color:#111}",
		"webkit":                "@media screen and (-webkit-min-device-pixel-ratio:0){.x{padding:0} h1{font-size:28px;color:#111}} @supports (-webkit-overflow-scrolling:touch) and (color:#ffff){.radio{display:block!important}} @media all and (-webkit-transform-3d){.sm{max-height:none!important}}",
		"phones":                "@media only screen and (max-width:620px){table.body h1{font-size:28px!important} .btn table{width:100%!important} *[class=mobile]{display:block!important;max-height:none!important}} @media screen and (max-width:480px) and (orientation:portrait){.first{width:100%!important}}",
		"entrance":              "@keyframes up{from{transform:translateY(8px)}to{transform:none}} h1{animation:up .4s ease}",
		"variables":             ":root{--ink:#222;--paper:#fff;--accent:#0b57d0} body{background:var(--paper);color:var(--ink)} .btn{background:var(--accent);color:var(--paper)}",
		"variables in the dark": ":root{--ink:#222;--paper:#fff} @media (prefers-color-scheme:dark){:root{--ink:#eee;--paper:#111}} body{background:var(--paper);color:var(--ink)}",
		"not and is":            "a:not(.btn){color:#0b57d0} :is(h1,h2){color:#111;margin:0 0 16px} p:where(.muted){color:#666}",
		"nested":                ".wrapper{h1{color:#111} & .btn{background:#0b57d0;color:#fff;&:hover{background:#0842a0}}}",
		"layers":                "@layer base,components;@layer base{h1{font-size:28px;color:#111}} @layer components{.btn{background:#0b57d0;color:#fff}}",
		"reset":                 "body,table,td,a{-webkit-text-size-adjust:100%} table{border-collapse:collapse!important} body{height:100%!important;margin:0!important;padding:0!important;width:100%!important} .ExternalClass{width:100%} .ExternalClass *{line-height:100%} #outlook a{padding:0} img{height:auto;border:0;line-height:100%} td{font-family:Helvetica Neue,Helvetica,Arial,sans-serif} p{font:14px/1.5 -apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif} h1{font:bold 28px/1.2 Georgia,'Times New Roman',serif}",
		"modern colors":         "h1{color:rgb(17 24 39)} p{color:rgb(55 65 81/1)} .btn{background:rgb(11 87 208/var(--o,1));color:hsl(0 0% 100%)}",
		"backgrounds":           ".wrapper{background:#fff url(https://example.com/a.png) no-repeat center top/cover;background:url('https://example.com/a.png') 0 0 repeat-x #fff} .btn{background:linear-gradient(180deg,#0b57d0,#0842a0);color:#fff}",
		"zoom":                  "h1{zoom:1;transform:translateZ(0);letter-spacing:-0.5px;margin:0 auto;text-indent:0} img{filter:grayscale(1)}",
		"clear floats":          ".wrapper:before,.wrapper:after{content:' ';display:table} .wrapper:after{clear:both} .muted::first-line{color:#666}",
		"calc":                  ".wrapper{width:calc(100% - 32px);max-width:min(600px,100%);height:auto!important} h1{font-size:clamp(20px,4vw,32px);margin:calc(1em + 4px) 0}",
	} {
		page := fromHTML("<!DOCTYPE html><html><head><style>"+hide+sheet+"</style></head>"+body, "Winter letter")
		if page.veiled || page.hidden {
			t.Errorf("%s: veiled = %v, hidden = %v", name, page.veiled, page.hidden)
		}
	}
}
