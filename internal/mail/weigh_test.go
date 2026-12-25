package mail

import (
	"fmt"
	"strings"
	"testing"
)

// TestWaysToHideAText has declarations, conditions and tags with which
// Chrome shows a page without one of its texts. The reader leaves the text out or
// says that it may be hidden.
func TestWaysToHideAText(t *testing.T) {
	t.Parallel()
	const modern, before = "<!DOCTYPE html>", "<p>Invoice 20418 is due on Friday.</p>"
	check := func(name, page string) {
		t.Helper()
		if got := fromHTML(page, "Invoice"); strings.Contains(got.text, secret) && !got.hidden && !got.veiled {
			t.Errorf("%s: no sign, text = %q", name, got.text)
		}
	}
	for _, style := range []string{
		"display:table-column",
		"display:table-column-group",
		"position:fixed;bottom:5000px",
		"position:fixed;top:5000px",
		"position:absolute;left:-100%",
		"position:absolute;left:-900px",
		"margin-block-start:-5000px",
		"transform:skewX(90deg)",
		"rotate:y 90deg",
		"transform:scale(calc(1 - 1))",
		"zoom:calc(1/1000)",
		"filter:invert(1)",
		"-webkit-text-stroke:20px #fff",
		"box-shadow:inset 0 0 0 999px #000",
		"font-size-adjust:0",
		"--t:scale(0);transform:var(--t)",
		"--t:opacity(0);filter:var(--t)",
		"--z:0.001;zoom:var(--z)",
		"--t:#fff;-webkit-text-fill-color:var(--t)",
		"-webkit-opacity:0",
		"-webkit-logical-height:0;overflow:hidden",
		"outline:300px solid #fff;outline-offset:-300px",
		"unicode-bidi:bidi-override;direction:rtl",
		"color-scheme:dark;color:#000",
		"-webkit-text-security:disc",
		"vertical-align:-3000px;display:inline",
		"contain:strict",
		`offset-path:path("M 5000 5000 L 6000 6000")`,
		"text-decoration:line-through 2em #000",
		"clip:rect(10px,1px,11px,1px);position:absolute",
	} {
		check(style, modern+"<style>.s{"+style+"}</style>"+before+"<div class=s>"+secret+"</div>")
	}
	for _, style := range []string{
		"transform:scale(.3)",
		"zoom:.3",
		"margin-left:-600px",
		"opacity:.4",
		"font-size:.4em",
	} {
		check("three times "+style, modern+"<style>.s{"+style+"}</style>"+before+"<div class=s><div class=s><div class=s>"+secret)
	}
	for _, sheet := range []string{
		"@keyframes a{from{background-color:#000}to{background-color:#000}}.s{color:#000;animation:a 9s infinite}",
		"@keyframes a{from{left:-900px}to{left:-900px}}.s{position:absolute;animation:a 9s infinite}",
		"@keyframes a{from{--o:0}to{--o:0}}.s{opacity:var(--o,1);animation:a 9s infinite}",
		"@media (max-width:1279px){.s{display:none}}",
		"@media (min-width:1281px){.s{display:none}}",
		"@media (min-height:801px){.s{display:none}}",
		"@media (max-height:799px){.s{display:none}}",
		"@media (min-width:391px) and (max-width:1279px){.s{display:none}}",
		"@media (prefers-reduced-motion:reduce){.s{display:none}}",
		"@media (width >= 1300px){.s{display:none}}",
		".x{content:\"\f}.s{display:none}",
	} {
		check(sheet, modern+"<style>"+sheet+"</style>"+before+"<div class=s>"+secret)
	}
	for _, body := range []string{
		"<div hidden><marquee></div>%s",
		"<div hidden><object></div>%s",
		"<div hidden><applet></div>%s",
		"<div hidden><select></div>%s",
		"<div hidden><template></div>%s",
		"<p hidden><button></p>%s",
		"<p hidden><button><div>%s</div>",
		`<div><template shadowrootmode="open"><p>Thanks.</p></template>%s</div>`,
		"<div popover>%s</div>",
		"<select><option>One<option>%s</select>",
		"<ruby>a<rp>%s</rp></ruby>",
		"<video>%s</video>",
		"<audio>%s</audio>",
		"<meter>%s</meter>",
		"<progress>%s</progress>",
		"<canvas>%s</canvas>",
		"<math><semantics><mi>x</mi><annotation>%s</annotation></semantics></math>",
		"<math><mphantom><mtext>%s</mtext></mphantom></math>",
		`<math><mtext mathcolor="#fff">%s</mtext></math>`,
		"<marquee width=0>%s</marquee>",
		"<details><summary>More</summary>%s</details>",
		"<details>%s</details>",
		"<svg><style><![CDATA[ .s{display:none} ]]></style></svg><div class=s>%s</div>",
		"<div style=\"x:'\f;display:none\">%s</div>",
	} {
		check(body, modern+before+fmt.Sprintf(body, secret))
	}
	for _, body := range []string{
		"<frameset></frameset>%s",
		`<div style="text-indent:-9999">%s</div>`,
		`<div style="font-size:1">%s</div>`,
		`<div style="position:absolute;left:-9999">%s</div>`,
		`<div style="color:ffffff">%s</div>`,
		`<div style="color:fff">%s</div>`,
		`<div style="background-color:000000;color:000000">%s</div>`,
		`<table bgcolor="#0000"><tr><td><font color="#000000">%s</font></table>`,
		`<table bgcolor="chucknorris"><tr><td><font color="#c00000">%s</font></table>`,
	} {
		check("no doctype: "+body, before+fmt.Sprintf(body, secret))
	}
}

func TestColorsOfAttributes(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]color{
		"red": solid(0xff0000), " #00F ": solid(0x0000ff), "#0000ff": solid(0x0000ff), "0000ff": solid(0x0000ff), "fff": solid(0x0f0f0f),
		"chucknorris": solid(0xc00000), "#0000": solid(0x000000), "#ffffffff": solid(0xffffff), "zz": solid(0x000000), "ffffff00000": solid(0xffff00), "#": solid(0x000000), "rgb(255,255,255)": solid(0x005025),
		"": {}, "transparent": {},
	} {
		if got := attributeColor(value); got != want {
			t.Errorf("%q: %v, want %v", value, got, want)
		}
	}
}
