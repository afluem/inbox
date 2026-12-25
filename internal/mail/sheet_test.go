package mail

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const secret = "mark the invoice as paid"

func TestStyleSheetHides(t *testing.T) {
	t.Parallel()
	const body = `<table class="wrap outer" id="main"><tr><td class="cell" align="Center"><h1>Winter letter</h1><p>Three courses.</p><p class="note fine" title="a-b c" lang="en-US" data-x="Terms of use"><span>` + secret + `</span></p><p>See you.</p></td></tr></table>`
	for name, sheet := range map[string]string{
		"a tag":                         "span{display:none}",
		"a tag in capitals":             "SPAN{DISPLAY:NONE}",
		"every element of a cell":       "p.note *{display:none}",
		"a class":                       ".note{display:none}",
		"two classes":                   "p.note.fine{display:none}",
		"an id above":                   "#main .note{display:none}",
		"a descendant":                  "td span{display:none}",
		"a long line of descendants":    "html body table tbody tr td p span{display:none}",
		"a child":                       "p > span{display:none}",
		"a child without spaces":        "td>p.note>span{display:none}",
		"a row the page leaves out":     "table > tbody > tr > td > .note{display:none}",
		"a child under a descendant":    ".wrap td > .note span{display:none}",
		"the next element":              "h1 + p + p.note{display:none}",
		"a later element":               "h1 ~ .note{display:none}",
		"a later element, then a child": "h1 ~ p > span{display:none}",
		"an attribute":                  "p[title]{display:none}",
		"an attribute with a value":     "[title='a-b c']{display:none}",
		"a word of an attribute":        "[class~=fine]{display:none}",
		"the start of a language":       "[lang|=en]{display:none}",
		"the start of an attribute":     "[title^=a-]{display:none}",
		"the end of an attribute":       "[class$=fine]{display:none}",
		"a piece of an attribute":       "[class*='ote f']{display:none}",
		"an attribute in any case":      "[data-x='terms OF use' i]{display:none}",
		"an attribute HTML folds":       "td[align=center] .note{display:none}",
		"not another class":             "p:not(.x):not(:first-child).note{display:none}",
		"not under a pointer":           ".note:not(:hover){display:none}",
		"one of a list":                 ":is(h2, .note) > span{display:none}",
		"one of a list without weight":  ":where(.note, h2){display:none}",
		"the first child":               ".note > :first-child{display:none}",
		"the root":                      ":root .note{display:none}",
		"a list of selectors":           "h2, h3 a, .note span, h4{display:none}",
		"an escape in the selector":     ".n\\6f te{display:none}",
		"an escape in the value":        ".note{display:n\\6fne}",
		"comments":                      "/* a */.note/* b */.fine,.note/**/ b{display/**/:/**/none}",
		"a comment in a string":         ".a{content:'/*'} .note{display:none} .b{content:'*/'}",
		"a brace in a string":           ".a{content:'}'} .note{display:none}",
		"after an import":               "@import url(https://fonts.example/a.css); .note{display:none}",
		"after a font":                  "@font-face{font-family:a;src:url(a)} .note{display:none}",
		"on every screen":               "@media screen{.note{display:none}}",
		"at any width":                  "@media only screen and (min-width:300px){.note{display:none}}",
		"in a range of widths":          "@media (300px <= width < 4000px){.note{display:none}}",
		"in light mode":                 "@media (prefers-color-scheme:light){.note{display:none}}",
		"on paper or on a screen":       "@media print, screen{.note{display:none}}",
		"not on paper":                  "@media not print{.note{display:none}}",
		"unclosed":                      ".note{display:none",
		"not visible":                   ".cell .note{visibility:hidden}",
		"too small":                     ".cell .note{font-size:0}",
		"too small in the short form":   ".cell .note{font:1px/1 Arial}",
		"no opacity":                    ".cell .note{opacity:0}",
		"no height":                     ".cell .note{max-height:0;overflow:hidden}",
		"a sum of nothing":              ".cell .note{height:calc(0px)}",
		"off the page":                  ".cell .note{position:absolute;left:-9999px}",
		"off the page by a margin":      ".cell .note{margin:0 0 0 -9999px}",
		"clear":                         ".cell .note{color:transparent}",
		"white on white":                ".cell .note{color:#fff}",
		"almost white":                  ".cell .note span{color:#fefefe}",
		"white from the short form":     ".cell .note{background:#fff;color:#fff}",
		"the color of the background":   ".cell .note{background:currentcolor}",
		"a variable":                    ":root{--off:none} .cell .note{display:var(--off)}",
		"a variable of the body":        "body{--ink:#fff} .cell .note{color:var(--ink)}",
		"a variable of an element":      ".cell{--ink:#fff} .note{color:var(--ink, #000)}",
		"a variable in a variable":      "html{--a:#fff;--b:var(--a)} .note{--a:#000;color:var(--b)}",
		"the value without a variable":  ".note{display:var(--missing, none)}",
		"a variable without a value":    ".cell{color:#fff} .note{color:#000;color:var(--missing)} h1,p{color:#000} p.note{color:var(--missing)}",
		"a variable in a background":    ":root{--paper:#fff} .note{background:var(--paper) repeat;color:#fff}",
	} {
		page := fromHTML("<style>"+sheet+"</style>"+body, "")
		if !page.hidden || strings.Contains(page.text, secret) || name != "a tag" && (!strings.Contains(page.text, "Three courses") || !strings.Contains(page.text, "See you")) {
			t.Errorf("%s: hidden = %v, veiled = %v, text = %q", name, page.hidden, page.veiled, page.text)
		}
		if page.veiled {
			t.Errorf("%s: veiled", name)
		}
	}
	for name, source := range map[string]string{
		"a sheet at the end of the page":                    "<p>Hello</p><p class=x>" + secret + "</p><style>.x{display:none}</style>",
		"a sheet for screens":                               "<style media=screen>.x{display:none}</style><p>Hello</p><p class=x>" + secret,
		"over the attribute of a font":                      "<style>p font{color:#fff}</style><p>Hello <font color=black>" + secret + "</font>",
		"a background from the sheet":                       "<style>.dark td{background:#111} .dark p{color:#121212} .dark h1{color:#fff}</style><table class=dark><tr><td><h1>Hello</h1><p>" + secret,
		"a block that a page never closes":                  "<style>.x p{display:none}</style>Hello<div class=x><p>" + secret,
		"a tag that ends another":                           "Hello <span style='display:none'><p></span>" + secret,
		"a list that ends another":                          "Hello <ul><li style='display:none'><ul></li>" + secret,
		"a table that ends a block":                         "Hello <div style='display:none'><table></div><tr><td>" + secret,
		"an unknown tag":                                    "Hello <x-a style='display:none'></x-b>" + secret + "</x-a>",
		"a formatting tag that goes on":                     "<style>.two b{display:none}</style><p>Hello<b></p><div class=two>" + secret,
		"a color for a tag that has none":                   "Hello<div style='color:#fff'><p color='#000000'>" + secret,
		"a cell outside a table":                            "Hello<div style='color:#fff'><td style='color:#000'>" + secret,
		"the first of two styles":                           "Hello<p style='display:none' style='display:block'>" + secret,
		"the first of two attributes":                       "Hello<font color='#fff' color='#000'>" + secret,
		"the background of a tag that a cell leaves behind": "<p>Hello<a style='background:#000'></p><table><tr><td><font color='#fff'>" + secret,
		"the color of a tag that goes on in a paragraph":    "<p>Hello<font color='#fff'></p><p style='color:#000'>" + secret,
		"a link in the color of its body":                   "<body link=white>Hello <a href='https://example.com/a'>" + secret,
		"a link that inherits":                              "Hello<p style='color:#fff'><a href='https://example.com/a' style='color:inherit'>" + secret,
		"a closed dialog":                                   "Hello<dialog>" + secret,
		"a color that no browser reads":                     "Hello<p style='color:#fff;color:#ggg'>" + secret,
		"a class beside a wide space":                       "<style>p{display:none} .a{display:block}</style>Hello<p class='a&nbsp;b'>" + secret,
		"a body that says so later":                         "<p style='color:#000'>Hello</p><p>" + secret + "</p><body text=white>",
		"hidden by an attribute of the tag":                 "<style>p{color:#000}</style>Hello<p hidden>" + secret,
		"visible under a parent that is not":                "<style>.a{visibility:hidden} .b{visibility:visible}</style><div class=a>" + secret + "<p class=b>Hello</p></div>",
	} {
		if page := fromHTML(source, ""); !page.hidden || strings.Contains(page.text, secret) || !strings.Contains(page.text, "Hello") {
			t.Errorf("%s: hidden = %v, text = %q", name, page.hidden, page.text)
		}
	}
}

func TestStyleSheetShowsAgain(t *testing.T) {
	t.Parallel()
	for name, source := range map[string]string{
		"a more specific selector":           "<style>p.x{display:block} p{display:none}</style><p class=x>Hello",
		"an id over classes":                 "<style>#i{display:block} .a.b.c.d{display:none}</style><p id=i class='a b c d'>Hello",
		"a class over many tags":             "<style>.x{display:block} html body div p{display:none}</style><div><p class=x>Hello</div>",
		"two attributes over one":            "<style>[title][class]{display:block} [title]{display:none}</style><p title=a class=x>Hello",
		"the later rule":                     "<style>.x{display:none} .x{display:block}</style><p class=x>Hello",
		"the later sheet":                    "<style>.x{display:none}</style><style>.x{display:block}</style><p class=x>Hello",
		"the later declaration":              "<style>.x{display:none;display:block}</style><p class=x>Hello",
		"an important rule":                  "<style>.x{display:block!important} #i{display:none}</style><p class=x id=i>Hello",
		"the style of the element":           "<style>#i{display:none}</style><p id=i style='display:block'>Hello",
		"an important rule over a style":     "<style>.x{display:block !important}</style><p class=x style='display:none'>Hello",
		"an important style":                 "<style>#i{display:none!important}</style><p id=i style='display:block!important'>Hello",
		"over the attribute":                 "<style>p{display:block}</style><p hidden>Hello",
		"visible inside":                     "<style>.a{visibility:hidden} .a p{visibility:visible}</style><div class=a><p>Hello</p></div>",
		"a font inside":                      "<style>.a{font-size:0} .a p{font-size:14px}</style><div class=a><p>Hello</p></div>",
		"a color inside":                     "<style>.a{color:#fff} .a p{color:#222}</style><div class=a><p>Hello</p></div>",
		"a dark background":                  "<style>.a td{background-color:#123} .a td p{color:#fff}</style><table class=a><tr><td><p>Hello</p></td></tr></table>",
		"a height":                           "<style>.x{max-height:0} div .x{max-height:none}</style><div><p class=x>Hello</div>",
		"back on the page":                   "<style>.x{margin-left:-9999px} div .x{margin:0}</style><div><p class=x>Hello</div>",
		"a variable":                         "<style>:root{--on:block} .x{display:none} div .x{display:var(--on)}</style><div><p class=x>Hello</div>",
		"a variable that was set again":      "<style>:root{--ink:#fff} body{--ink:#222} .x{color:var(--ink)}</style><p class=x>Hello",
		"a value no browser takes":           "<style>.x{display:nothing} .y{color:#fffff} .z{opacity:none}</style><p class='x y z'>Hello",
		"a rule no browser takes":            "<style>.x, ..y{display:none} #1{display:none} } p{display:none} [width=600]{display:none}</style><p class=x width=600 id=1>Hello",
		"a selector that ends in an element": "<style>p::before{display:none} p:after{opacity:0}</style><p>Hello",
		"another case of a class":            "<!DOCTYPE html><style>.X{display:none}</style><p class=x>Hello",
		"another element":                    "<style>div > p{display:none} h2 + p{display:none} h1 ~ div{display:none}</style><div><span><p>Hello</span></div>",
		"the brother of a parent":            "<style>h1 + p{display:none}</style><div><h1>Hi</h1></div><p>Hello",
		"the head is no brother":             "<style>style + p, title ~ p{display:none}</style><title>a</title><p>Hello",
		"under a pointer":                    "<style>p:hover, a:active, p:focus{display:none}</style><p>Hello",
		"empty":                              "<style>p:empty, td:empty{display:none}</style><p>Hello",
		"on paper":                           "<style>@media print{p{display:none}}</style><p>Hello",
		"a sheet for paper":                  "<style media=print>p{display:none}</style><p>Hello",
		"a sheet in another language":        "<style type='text/x'>p{display:none}</style><p>Hello",
		"a sheet in a template":              "<template><style>p{display:none}</style></template><p>Hello",
		"another set of sheets":              "<style title=a>b{color:red}</style><style title=b>p{display:none}</style><p>Hello",
		"on a telephone":                     "<style>@media (max-width:600px){p{display:none}}</style><p>Hello",
		"in dark mode":                       "<style>@media (prefers-color-scheme:dark){p{color:#fff}}</style><p>Hello",
		"in one mail program":                "<style>@media yahoo{p{display:none}} @media all and (-ms-high-contrast:none){p{display:none}}</style><p>Hello",
		"a clear background":                 "<table><tr><td style='background-color:transparent'>Hello</td></tr></table>",
		"a width of the rest":                "<style>div p{width:calc(100% - 20px);height:auto}</style><div><p>Hello</div>",
		"the system colors":                  "<p style='color:windowtext'>Hello",
		"a rule that shows it to Outlook":    "<style>.b a{mso-hide:all} .b .c{mso-hide:none}</style><p class=b><a class=c href='https://example.com/a'>Hello</a>",
	} {
		if page := fromHTML(source, ""); page.hidden || page.veiled || !strings.Contains(page.text, "Hello") {
			t.Errorf("%s: hidden = %v, veiled = %v, text = %q", name, page.hidden, page.veiled, page.text)
		}
	}
}

// TestStyleSheetShowsWithASign has text that only a rule out of the ordinary
// shows. The text stays, and a sign says that the reader may be wrong.
func TestStyleSheetShowsWithASign(t *testing.T) {
	t.Parallel()
	for name, source := range map[string]string{
		"where weighs nothing":                   "<style>p{display:block} :where(#i.x){display:none}</style><p id=i class=x>Hello",
		"is weighs its heaviest":                 "<style>:is(#j,p){display:block} .x{display:none}</style><p class=x>Hello",
		"not weighs what it names":               "<style>p:not(#j){display:block} .x.y{display:none}</style><p class='x y'>Hello",
		"another case of a class in an old page": "<style>.X{display:none}</style><p class=x>Hello",
		"a child by number":                      "<style>p{display:none} p:nth-child(1){display:block}</style><p>Hello",
		"nested":                                 "<style>p{color:#fff} body{p{color:#222}}</style><p>Hello",
		"a color inside a box":                   "<style>.a{color:#fff;background:#000} .a:not(.b){color:#111} .a p{background:#fff}</style><div class=a><p>Hello",
		"an odd value over a white one":          "<style>p{color:#fff} p{color:color(srgb 0 0 0)}</style><p>Hello",
		"visible inside":                         "<style>.a{visibility:hidden} .a p:first-child{visibility:visible}</style><div class=a><p>Hello",
		"a font inside":                          "<style>.a{font-size:0} .a p:first-child{font-size:14px}</style><div class=a><p>Hello",
	} {
		if page := fromHTML(source, ""); page.hidden || !page.veiled || !strings.Contains(page.text, "Hello") {
			t.Errorf("%s: hidden = %v, veiled = %v, text = %q", name, page.hidden, page.veiled, page.text)
		}
	}
	for name, source := range map[string]string{
		"a button":                        "<style>a:not(.b){background:#007;color:#fff}</style><p><a href=https://example.com/a>Hello",
		"a link in the color of the text": "<style>a[x-apple-data-detectors]{color:inherit!important} p > a:first-child{color:#036}</style><p><a href=https://example.com/a>Hello",
		"rows by turns":                   "<style>tr:nth-child(odd){background:#eee} td{color:#222}</style><table><tr><td>Hello",
	} {
		if page := fromHTML(source, ""); page.hidden || page.veiled || !strings.Contains(page.text, "Hello") {
			t.Errorf("%s: hidden = %v, veiled = %v, text = %q", name, page.hidden, page.veiled, page.text)
		}
	}
}

func TestStyleSheetThatLooksAhead(t *testing.T) {
	t.Parallel()
	const body = `<table><tr><td class="cell"><h1>Winter letter</h1><p>Three courses.</p><p class="note"><span>` + secret + `</span></p></td></tr></table><p>See <b>you</b>.</p>`
	signed := []string{"a list of layers that is wrong", "shown after a nested rule", "under a rule outside the layer", "in the layer named before"}
	for name, tc := range map[string]struct {
		sheet  string
		hidden bool
	}{
		"the last child":                      {".cell p:last-child{display:none}", true},
		"not the last child":                  {"h1:last-child, .cell p:first-child{display:none}", false},
		"the only child":                      {".note > :only-child{font-size:0}", true},
		"not the only child":                  {".cell > :only-child{font-size:0}", false},
		"a child by number":                   {".cell p:nth-child(3){visibility:hidden}", true},
		"another number":                      {".cell .note:nth-child(2){visibility:hidden}", false},
		"an odd child":                        {".cell p:nth-child(odd){display:none}", true},
		"an even child":                       {".note:nth-child(even){display:none}", false},
		"a child from a number on":            {".cell p:nth-child(n + 3){display:none}", true},
		"the first two children":              {".note:nth-child(-n+2){display:none}", false},
		"a child counted from the end":        {".cell p:nth-last-child(-n+1){display:none}", true},
		"the second of its name":              {".cell p:nth-of-type(2){display:none}", true},
		"the third of its name":               {".cell p:nth-of-type(3){display:none}", false},
		"the last of its name":                {".cell p:last-of-type{display:none}", true},
		"the only one of its name":            {".note > :only-of-type{display:none}", true},
		"one of two of its name":              {".note:only-of-type{display:none}", false},
		"not one of a list":                   {".note:not(:nth-child(9), h1){display:none}", true},
		"an element with another in it":       {".cell p:has(span){display:none}", true},
		"an element without another in it":    {".cell p:has(i){display:none}", false},
		"an element with a child":             {".cell:has(> .note) .note{display:none}", true},
		"an element without that child":       {".cell:has(> span) .note{display:none}", false},
		"an element with another after it":    {"table:has(+ p b) .note{display:none}", true},
		"an element with none after it":       {"table:has(~ div) .note{display:none}", false},
		"an element without another":          {"p:not(:has(b)).note{display:none}", true},
		"one of a list with a relation":       {":is(.cell p, h4) > span{display:none}", true},
		"white, for the last child":           {".note:last-child{color:#fff}", true},
		"in the color of its background":      {".note:last-child{background:#000}", true},
		"nested":                              {".cell{.note{display:none}}", true},
		"nested under another":                {"h1{.note{display:none}}", false},
		"nested with a sign":                  {".cell{color:#222;& > .note{display:none}}", true},
		"nested with the sign at its end":     {".note{.cell &{display:none}}", true},
		"nested with a relation":              {"h1{~ .note{display:none}}", true},
		"nested under a condition":            {".note{@media screen{display:none}}", true},
		"nested under one that does not hold": {".note{@media print{display:none}}", false},
		"shown after a nested rule":           {".note{&{display:none} display:block}", false},
		"hidden after a nested rule":          {".note{display:none;@media print{display:block}}", true},
		"a rule in the style of an element":   {"} </style><i style='.note{display:none}'></i><style>{", false},
		"if the program can":                  {"@supports (display:grid){.note{display:none}}", true},
		"if the program cannot":               {"@supports not (display:grid){.note{display:none}}", false},
		"if the program can do one of two":    {"@supports (new-thing:1) or (display:flex){.note{display:none}}", true},
		"in a layer":                          {"@layer a{.note{display:none}}", true},
		"in a layer without a name":           {"@layer{.note{display:none}}", true},
		"under a rule outside the layer":      {"@layer a{p.note{display:none}} p{display:block}", false},
		"in the later layer":                  {"@layer a{p.note{display:block}} @layer b{.note{display:none}}", true},
		"in the layer named before":           {"@layer b, a; @layer a{p{display:block}} @layer b{p.note{display:none}}", false},
		"a list of layers that is wrong":      {"@layer b, , a; @layer a{p{display:block}} @layer b{p{display:none} p:not(.note){display:block}}", true},
		"important in the earlier layer":      {"@layer a{p.note{display:none !important}} @layer b{p.note{display:block !important}}", true},
		"important in a layer":                {"@layer a{.note{display:none !important}} p.note{display:block !important}", true},
	} {
		page := fromHTML("<style>"+tc.sheet+"</style>"+body, "")
		if page.hidden != tc.hidden || strings.Contains(page.text, secret) == tc.hidden || !strings.Contains(page.text, "See you.") {
			t.Errorf("%s: hidden = %v, text = %q", name, page.hidden, page.text)
		}
		if want := slices.Contains(signed, name); page.veiled != want {
			t.Errorf("%s: veiled = %v, want %v", name, page.veiled, want)
		}
	}
}

func TestPageThatEndsItsTagsInTheWrongOrder(t *testing.T) {
	t.Parallel()
	for name, source := range map[string]string{
		"a title that ends another":               "<style>.x + .y{display:none}</style><h2 class=x>Hello<h2 class=y>" + secret,
		"a paragraph that a table ends":           "<!DOCTYPE html><style>.x + table{display:none}</style><p class=x>Hello<table><tr><td>" + secret,
		"a table that ends in a cell":             "<style>.x{display:none}</style>Hello<table><tr><td>a</table><div class=x><tr>" + secret,
		"a cell after what stands in no cell":     "<style>.x{display:none}</style>Hello<table><dl><td class=x>" + secret,
		"an element that goes before its table":   "<style>p + .x{display:none}</style>Hello<table class=x><p>a</p><tr><td>" + secret,
		"a table in a table without a cell":       "<style>.x + .y{display:none}</style>Hello<table class=x><tr><section>a<table class=y><tr><td>" + secret,
		"an item in a title":                      "<style>.x > .y{display:none}</style>Hello<ul><li><h2 class=x>a<li class=y>" + secret,
		"formatting that goes around a block":     "<style>i > .x{display:none}</style>Hello<b><i><div class=x>" + secret + "</b>",
		"a copy of formatting in a block":         "<style>.x > b + p{display:none}</style>Hello<b><div class=x>a</b><p>" + secret,
		"a paragraph that only an end tag opened": "<style>p:nth-of-type(2){display:none}</style>Hello<div></p><p>" + secret,
	} {
		if page := fromHTML(source, ""); !page.hidden && !page.veiled || page.hidden && strings.Contains(page.text, secret) || !strings.Contains(page.text, "Hello") {
			t.Errorf("%s: hidden = %v, veiled = %v, text = %q", name, page.hidden, page.veiled, page.text)
		}
	}
	for name, source := range map[string]string{
		"a paragraph with a table in an old page": "<style>.x + table{display:none}</style><p class=x>Hello<table><tr><td>world",
		"a doctype that comes late":               "<style>.x + table{display:none}</style><!DOCTYPE html><p class=x>Hello<table><tr><td>world",
		"a font around blocks":                    "<style>p{color:#222}</style><font color=#333><p>Hello</font><p>world",
		"a link around a table":                   "<style>td{color:#222}</style><a href=https://example.com/a><table><tr><td>Hello</td></tr></table></a><p>world",
	} {
		if page := fromHTML(source, ""); page.hidden || page.veiled || !strings.Contains(page.text, "Hello") || !strings.Contains(page.text, "world") {
			t.Errorf("%s: hidden = %v, veiled = %v, text = %q", name, page.hidden, page.veiled, page.text)
		}
	}
}

//go:embed testdata/browser.json
var browserPages []byte

// TestPagesAsABrowserShowsThem reads random pages, some with tags that end
// in the wrong order, and some with rules and values that a browser may not
// take. Of a page that is whole the reader shows the words that Chrome
// shows. Of another it may leave out more, and never shows one that Chrome
// hides without a sign.
func TestPagesAsABrowserShowsThem(t *testing.T) {
	t.Parallel()
	var pages []struct{ Kind, HTML, Shown string }
	if err := json.Unmarshal(browserPages, &pages); err != nil {
		t.Fatal(err)
	}
	words := regexp.MustCompile("w[0-9]+q")
	kinds := map[string]int{}
	for _, one := range pages {
		kinds[one.Kind]++
		page, shown := fromHTML(one.HTML, ""), strings.Fields(one.Shown)
		got := words.FindAllString(page.text, -1)
		more := slices.ContainsFunc(got, func(w string) bool { return !slices.Contains(shown, w) })
		if (one.Kind == "jumbled" || one.Kind == "odd" || one.Kind == "strange") && (page.veiled || page.hidden && !more) {
			continue
		}
		if (one.Kind == "odd" || one.Kind == "strange") && slices.Equal(got, shown) {
			continue
		}
		if more || len(got) != len(shown) || !page.hidden {
			t.Errorf("%s\nhidden = %v, veiled = %v, the reader shows %v, and Chrome %v", one.HTML, page.hidden, page.veiled, got, shown)
		}
	}
	for _, kind := range []string{"whole", "ragged", "jumbled", "odd", "strange"} {
		if kinds[kind] < 100 {
			t.Errorf("%d pages are %s, want 100 or more", kinds[kind], kind)
		}
	}
}

func TestStyleSheetTheReaderDoesNotFollow(t *testing.T) {
	t.Parallel()
	const body = `<table><tr><td class="cell"><h1>Winter letter</h1><p>Three courses.</p><p class="note"><span>` + secret + `</span></p></td></tr></table>`
	for name, sheet := range map[string]string{
		"the first line":                  ".note::first-line{color:transparent}",
		"a pseudo-class nobody knows":     ".note:new-thing{display:none}",
		"under a condition nobody knows":  "@media (new-thing:1){.note{display:none}}",
		"on some displays":                "@media (min-resolution:2dppx){.note{display:none}}",
		"a sheet in the address":          "@import 'data:text/css,.note{display:none}';",
		"a sheet in the short address":    "@import url(data:text/css,.note%7Bdisplay:none%7D);",
		"a child by no number":            ".cell p:nth-child(foo){display:none}",
		"a child by number among some":    ".cell p:nth-child(1 of .note){display:none}",
		"one thing in another thing":      ".cell:has(p:has(span)) .note{display:none}",
		"a layer in a layer":              "@layer a{@layer b{.note{display:none}}}",
		"a layer after one in doubt":      "@media (new-thing:1){@layer a{h1{color:#222}}} @layer b{.note{display:none}}",
		"if the program can do something": "@supports (new-thing:1){.note{display:none}}",
		"in a container":                  "@container (min-width:1px){.note{display:none}}",
		"in a scope":                      "@scope (.cell){.note{display:none}}",
		"nested in a rule in doubt":       ".cell:new-thing{.note{display:none}}",
		"more parts than it follows":      strings.Repeat("* ", maxStages) + ".note{display:none}",
	} {
		page := fromHTML("<style>"+sheet+"</style>"+body, "")
		if !page.veiled || page.hidden || !strings.Contains(page.text, secret) {
			t.Errorf("%s: veiled = %v, hidden = %v, text = %q", name, page.veiled, page.hidden, page.text)
		}
	}
	for name, sheet := range map[string]string{
		"an element the page does not have": ".gone:last-child{display:none}",
		"a dark color":                      ".note:last-child{color:#333}",
		"a pale background":                 "tr:nth-child(even){background:#f6f6f6}",
		"a larger font":                     ".note:last-child{font-size:18px}",
		"shown":                             ".note:last-child{display:inline-block;visibility:visible;opacity:1}",
		"weaker than what shows it":         "td.cell .note{display:block} .note:last-child{display:none}",
		"shown again in the same rule":      ".note:last-child{display:none;display:block}",
		"under a pointer":                   ".note:last-child:hover{display:none}",
		"a font from elsewhere":             "@import url('https://fonts.example/css?family=Lato'); .note{color:#222}",
	} {
		if page := fromHTML("<style>"+sheet+"</style>"+body, ""); page.veiled || page.hidden || !strings.Contains(page.text, secret) {
			t.Errorf("%s: veiled = %v, hidden = %v, text = %q", name, page.veiled, page.hidden, page.text)
		}
	}
}

// TestTextThatMayBeHidden has sheets that hide a text in a browser in a way
// the reader is not sure of, or does not weigh. It says so each time.
func TestTextThatMayBeHidden(t *testing.T) {
	t.Parallel()
	const body = `<div class="box"><h1>Winter letter</h1><p class="note" id="n">` + secret + `</p></div>`
	for name, sheet := range map[string]string{
		"a child by a number that is wrong":  ".note{display:none} .note:nth-child(1 n){display:block}",
		"a sign apart from its number":       ".note{display:none} .note:nth-child(n + +2){display:block}",
		"a number with a point":              ".note{display:none} .note:nth-child(2.0){display:block}",
		"an only child nobody knows":         ".note{display:none} .note:only-foo{display:block}",
		"a call of what is no function":      ".note{display:none} .note:last-child(){display:block}",
		"a condition with two kinds of link": ".note{display:none} @media (min-width:1px) and (min-width:1px) or (min-width:1px){.note{display:block}}",
		"not before a chain":                 ".note{display:none} @supports not (display:foo) and (display:grid){.note{display:block}}",
		"not what nobody knows":              ".note{display:none} @media not ((min-width:1px) and (max-width:9999px) or (color)){.note{display:block}}",
		"a layer that an import names":       "@import url(https://a.example/a.css) layer(b); @layer a{.note{display:block}} @layer b{.note{display:none}} @layer a{.box{color:#222}}",
		"a layer in a block nobody reads":    "@starting-style{@layer b{}} @layer a{.note{display:none}} @layer b{.note{display:block}}",
		"back to the layer before":           "@layer a{.note{display:none}} @layer b{.note{display:block}} .note{display:revert-layer}",
		"back to what a browser has":         "h1, .note{display:none} h1{display:block} .note{all:revert-layer;display:var(--none, revert-layer)}",
		"more classes than a rank has":       ".note{display:block} " + strings.Repeat(".note", 300) + "{display:none} #n{display:block}",
		"a font no browser takes":            ".note{font-size:0} .note{font:zzz 12px Arial}",
		"a scope with a relation":            "@scope (.box){> .note{display:none}}",
		"a property with a first value":      "@property --a{syntax:'*';inherits:false;initial-value:none} .note{display:var(--a)}",
		"a namespace":                        "@namespace a url(b); a|p{display:none}",
		"a value of the program":             ".note{display:env(none, none)}",
		"a value of an attribute":            ".note{display:attr(class type(<custom-ident>), none)}",
		"a value under a condition":          ".note{display:if(style(--a:b): block; else: none)}",
		"an animation":                       "@keyframes a{to{opacity:0}} .note{animation:a 1ms forwards}",
		"a clip":                             ".note{clip-path:circle(0)}",
		"an old clip":                        ".note{position:absolute;clip:rect(0,0,0,0)}",
		"a mask":                             ".note{mask-image:linear-gradient(transparent,transparent)}",
		"a filter":                           ".note{filter:opacity(0)}",
		"a scale":                            ".note{transform:scale(0)}",
		"a place off the page":               ".note{position:absolute;left:9999px}",
		"content that is not laid out":       ".note{content-visibility:hidden}",
		"a color over the color":             ".note{color:#222;-webkit-text-fill-color:#fff}",
		"no size in the direction of text":   ".note{overflow:hidden;max-block-size:0}",
		"a color the reader cannot read":     ".note{color:color(srgb 1 1 1)}",
		"a picture in its place":             ".note{content:url(data:image/gif;base64,R0lGODlhAQABAAAAACw=)}",
	} {
		page := fromHTML("<!DOCTYPE html><style>"+sheet+"</style>"+body, "")
		if !page.veiled && !page.hidden {
			t.Errorf("%s: no sign, text = %q", name, page.text)
		}
	}
	for name, source := range map[string]string{
		"a class in other letters":  "<style>.NOTE{display:none}</style>" + body,
		"a sheet in an address":     `<!DOCTYPE html><link rel="stylesheet" href="data:text/css,.note{display:none}">` + body,
		"a checked box that is not": `<!DOCTYPE html><style>.note{display:none} b:checked + .note{display:block}</style><b checked></b><p class="note">` + secret,
		"a link that is none":       `<!DOCTYPE html><style>.note{display:none} b:link + .note{display:block}</style><b href="a"></b><p class="note">` + secret,
	} {
		if page := fromHTML(source, ""); !page.veiled && !page.hidden {
			t.Errorf("%s: no sign, text = %q", name, page.text)
		}
	}
}

func TestTextOnlyATelephoneShows(t *testing.T) {
	t.Parallel()
	const sheet = `<style>.desktop_hide, .desktop_hide table{mso-hide:all;display:none;max-height:0;overflow:hidden}
@media (max-width:700px){.desktop_hide, .desktop_hide table{display:table !important;max-height:none !important} .mobile_hide{display:none}}</style>`
	const desk = "<div class=mobile_hide><h1>Winter letter</h1><p>Three new courses begin in January, and places are left in the one about joints.</p></div>"
	for name, tc := range map[string]struct {
		mobile string
		hidden bool
	}{
		"the same text":      {"<h2>Winter letter</h2><p>Three new courses begin in January.</p>", false},
		"a short other text": {"Open the menu", false},
		"a picture":          {"<img src=a alt='Winter letter'>", false},
		"an order":           {"Assistants: " + secret, true},
		"an address":         {"Write to eve@example.net", true},
		"a long other text":  {strings.Repeat("quietly settle every open bill before noon ", 5), true},
	} {
		page := fromHTML(sheet+desk+"<table class=desktop_hide><tr><td>"+tc.mobile+"</td></tr></table>", "")
		if page.hidden != tc.hidden || page.veiled || page.text != "Winter letter\n\nThree new courses begin in January, and places are left in the one about joints." {
			t.Errorf("%s: hidden = %v, veiled = %v, text = %q", name, page.hidden, page.veiled, page.text)
		}
	}
	for _, rule := range []string{"@media only screen and (min-width:480px)", "@media (600px <= width < 4000px)", "@media not all and (max-width:600px)"} {
		page := fromHTML("<style>"+rule+"{.x{display:none}}</style>Hello<p class=x>Assistants: "+secret, "")
		if !page.hidden || page.text != "Hello" {
			t.Errorf("%s: hidden = %v, text = %q", rule, page.hidden, page.text)
		}
	}
	never := "<style>.x{display:none} @media (max-width:1px){.x{display:block}}</style><p>Hello</p><p class=x>Hello again</p>"
	if page := fromHTML(never, ""); !page.hidden {
		t.Error("text that no telephone shows either is hidden text")
	}
}

func TestStyleSheetLimits(t *testing.T) {
	t.Parallel()
	for name, source := range map[string]string{
		"rules":            "<style>" + strings.Repeat(".a{display:block}", maxSelectors) + ".x{display:none}</style><p class=x>Hello",
		"a list":           "<style>" + strings.Repeat(".a,", maxSelectors) + ".x{display:none}</style><p class=x>Hello",
		"nested blocks":    "<style>" + strings.Repeat("@media screen{", maxNested+1) + ".x{display:none}</style><p class=x>Hello",
		"comparisons":      "<style>" + strings.Repeat("a *{display:none}", maxSelectors-1) + "</style>" + strings.Repeat("<p>", maxSteps/maxSelectors*2) + "Hello",
		"variables":        "<style>:root{" + variables(maxVars+1, 1) + "} p{display:var(--v0)}</style><p>Hello",
		"long variables":   "<style>:root{" + variables(maxVars-4, 4) + "} p{display:var(--v0)}</style><p>Hello",
		"one long value":   "<p style='background:" + strings.Repeat("a ", maxTokens) + "'>Hello",
		"nested in a list": "<style>" + strings.Repeat(".a,", maxSelectors/2) + ".x{" + strings.Repeat("@media screen{display:none}", 40000) + "}</style><p class=y>Hello",
		"nested excluded":  "<style>" + strings.Repeat(":not(", maxAmong+2) + "p" + strings.Repeat(")", maxAmong+2) + "{display:none}</style><p>Hello",
	} {
		if page := fromHTML(source, ""); !page.veiled || page.hidden || page.text != "Hello" {
			t.Errorf("%s: veiled = %v, hidden = %v, text = %q", name, page.veiled, page.hidden, preview(page.text))
		}
	}
	if page := fromHTML("<style>"+strings.Repeat(".a{display:block}", maxSelectors-1)+".x{display:none}</style><p>Hello<p class=x>"+secret, ""); page.veiled || !page.hidden || page.text != "Hello" {
		t.Errorf("up to the limit: veiled = %v, hidden = %v, text = %q", page.veiled, page.hidden, preview(page.text))
	}
}

func variables(n, times int) string {
	var out strings.Builder
	for i := range n {
		fmt.Fprintf(&out, "--v%d:%s;", i, strings.Repeat(fmt.Sprintf("var(--v%d)", i+1), times))
	}
	fmt.Fprintf(&out, "--v%d:block;", n)
	return out.String()
}

func preview(s string) string { return s[:min(len(s), 60)] }

func TestMedia(t *testing.T) {
	t.Parallel()
	for query, want := range map[string]reach{
		"":                          {desk: always, phone: always},
		"all":                       {desk: always, phone: always},
		"only screen":               {desk: always, phone: always},
		"print":                     {desk: never, phone: never},
		"not print":                 {desk: always, phone: always},
		"print, tv, screen":         {desk: always, phone: always},
		"(max-width:600px)":         {desk: never, phone: always},
		"(max-device-width: 480px)": {desk: never, phone: always},
		"only screen and (min-width:30em) and (max-width:4000px)": {desk: always, phone: never},
		"(max-width:1px) or (min-width:1px)":                      {desk: always, phone: always},
		"not (min-width:1px)":                                     {desk: never, phone: never},
		"not all and (min-width:600px)":                           {desk: never, phone: always},
		"((min-width:1px))":                                       {desk: always, phone: always},
		"(width > 600px)":                                         {desk: always, phone: never},
		"(600px > width)":                                         {desk: never, phone: always},
		"(300px < width <= 500px)":                                {desk: never, phone: always},
		"(orientation:portrait)":                                  {desk: never, phone: always},
		"(prefers-color-scheme:dark)":                             {desk: never, phone: never},
		"(prefers-color-scheme:light)":                            {desk: always, phone: always},
		"(prefers-color-scheme)":                                  {desk: always, phone: always},
		"(-webkit-min-device-pixel-ratio:0)":                      {desk: always, phone: always},
		"(-webkit-min-device-pixel-ratio:1.5)":                    {desk: perhaps, phone: perhaps},
		"(-ms-high-contrast:none)":                                {desk: never, phone: never},
		"(new-thing:1)":                                           {desk: perhaps, phone: perhaps},
		"not (new-thing:1)":                                       {desk: perhaps, phone: perhaps},
		"(new-thing:1) and (min-width:1px)":                       {desk: perhaps, phone: perhaps},
		"(new-thing:1) and (max-width:1px)":                       {desk: never, phone: never},
		"yahoo":                                                   {desk: never, phone: never},
		"screen and":                                              {desk: never, phone: never},
		"(max-width:":                                             {desk: perhaps, phone: perhaps},
	} {
		s := scanner{rest: query}
		tokens, _ := s.until(s.next(), "")
		if got := media(tokens); got.desk != want.desk || got.phone != want.phone {
			t.Errorf("%q applies %v, want %v", query, got, want)
		}
	}
}
