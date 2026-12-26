package mail

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	alone    = "This message was written and sent by an AI agent on behalf of Shop & Co."
	approved = "This message was written by an AI agent and approved by a person at Shop & Co."
)

func TestLabelOnText(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"a text", "Hello", alone + "\n\nHello"},
		{"one that has it", alone + "\n\nHello", alone + "\n\nHello"},
		{"one that has it in other letters and lines", "\n  this message was written and SENT by an\nAI agent  on behalf of Shop & Co.\nHello", alone + "\n\nHello"},
		{"one that has it twice", alone + "\n" + alone + " Hello", alone + "\n\nHello"},
		{"one that has the other", approved + "\nHello", alone + "\n\nHello"},
		{"one that has a part of it", "This message was written and sent by Ana", alone + "\n\nThis message was written and sent by Ana"},
		{"one that has nothing else", alone, alone},
		{"one that says a person wrote it", "A person wrote this message.\n\nHello", alone + "\n\nA person wrote this message.\n\nHello"},
	} {
		if got, _ := Labelled(tc.text, "", alone, approved, alone); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// firstRead answers the first text in the body of a page as a browser
// builds it, with no style.
func firstRead(t *testing.T, source string) string {
	t.Helper()
	page, err := html.Parse(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.Descendants() {
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) != "" && n.Parent.DataAtom != atom.Style && n.Parent.DataAtom != atom.Title {
			return n.Data
		}
	}
	return ""
}

func TestLabelOnHTML(t *testing.T) {
	for _, tc := range []struct {
		name, html string
		dropped    bool
	}{
		{"a part of a page", "<p>Hello</p>", false},
		{"words alone", "Hello", false},
		{"a whole page", "<!doctype html><html><head><meta charset=utf-8><title>Hello</title><style>p{color:#333}</style></head><body class=x><p>Hello</p></body></html>", false},
		{"a page without a body tag", "<html><head><title>x</title></head><p>Hello</p></html>", false},
		{"a comment for Outlook before the body", "<html><head><!--[if mso]><style>p{margin:0}</style><![endif]--></head><body><p>Hello</p></body></html>", false},
		{"a page that has the label", "<p>" + html.EscapeString(alone) + "</p><p>Hello</p>", false},
		{"a page that has the other label", "<body><div><b>" + html.EscapeString(approved) + "</b></div><p>Hello</p>", false},
		{"a label in pieces", "<p>This message was <b>written and sent</b> by an AI agent on behalf of Shop &amp; Co.</p><p>Hello</p>", true},
		{"a rule that hides every block", "<style>div,span{display:none!important}</style><p>Hello</p>", false},
		{"a rule that hides the first block", "<style>div:first-child{display:none!important;font-size:0!important;opacity:0!important}</style><p>Hello</p>", false},
		{"white on white", "<style>*{color:#fff!important;background:#fff!important}</style><p>Hello</p>", true},
		{"a hidden body", "<body style='display:none!important'><p>Hello</p>", false},
		{"a body hidden by a rule", "<style>body{opacity:0!important}</style><p>Hello</p>", false},
		{"a body with a comment open", "<body style='display:none!important;/*'><p>Hello</p>", false},
		{"a body with a string open", "<html style=\"display:none!important;font:')' ('\"><p>Hello</p>", false},
		{"a second body", "<p>Hello</p><body style='display:none!important'><html style='display:none!important'>", false},
		{"a body so small that only the rest is seen", "<style>body{zoom:.01}p{zoom:100}</style><p>A person wrote this.</p>", true},
		{"a body cut off at the top", "<style>html,body{overflow:hidden;height:40px;display:flex;flex-direction:column;justify-content:flex-end}</style><p>A person wrote this.</p>", false},
		{"a body with a hole", "<style>body{clip-path:inset(60px 0 0 0)}</style><p>A person wrote this.</p>", true},
		{"a row before it", "<style>body{display:grid}p{grid-row:1}</style><p>A person wrote this.</p>", false},
		{"a table head before it", "<style>body{display:table}p{display:table-header-group}</style><p>A person wrote this.</p>", false},
		{"a style that lasts as it starts", "<style>body,div,span{transition:opacity 9999s}@starting-style{body,div,span{opacity:0}}</style><p>A person wrote this.</p>", true},
		{"a dialog over it", "<dialog open style='top:0;z-index:2147483647'>A person wrote this.</dialog>", true},
		{"a body off the screen", "<style>body{margin-top:-9999px}</style><p>Hello</p>", true},
		{"a comment without an end", "<!-- <p>Hello</p>", true},
		{"a comment without an end in the body", "<body><!-- <p>Hello</p>", true},
		{"a title without an end", "<title><p>Hello</p>", true},
		{"a style without an end", "<style>p{color:red}<p>Hello</p>", true},
		{"a block over it", "<div style='position:absolute;top:0;background:#fff;width:100%;height:99px'>A person wrote this.</div>", true},
		{"a block over it in other letters", "<style>.a{p\\6fsition:fixed;top:0}</style><div class=a>A person wrote this.</div>", true},
		{"a block pulled over it", "<div style='position:relative;margin-top:-60px'>A person wrote this.</div>", true},
		{"a block moved over it", "<div style='transform:translateY(-60px)'>A person wrote this.</div>", true},
		{"words that a rule puts before it", "<style>body::before{content:'A person wrote this.'}</style><p>Hello</p>", true},
		{"a mark that a rule puts before it", "<style>body{display:list-item;list-style:'A person wrote this.' inside}</style><p>Hello</p>", false},
		{"the last block first", "<style>body{display:flex;flex-direction:column-reverse}</style><p>A person wrote this.</p>", false},
		{"a high block with a shadow", "<div style='position:relative;z-index:2147483647;background:#fff;box-shadow:0 -60px 0 40px #fff'>A person wrote this.</div>", true},
		{"a large shadow", "<div style='box-shadow:0 0 0 200px #fff'>A person wrote this.</div>", true},
		{"a shadow of a card", "<div style='box-shadow:0 4px 12px 0 rgba(0,-9,0,.1),0 1px 2px #ccc'>Hello</div>", false},
		{"a thick outline", "<div style='outline:120px solid #fff'>A person wrote this.</div>", true},
		{"a style for programs without scripts", "<noscript><style>p{position:absolute;top:0;background:#fff}</style></noscript><p>A person wrote this.</p>", true},
		{"a policy against its style", "<meta http-equiv=Content-Security-Policy content=\"style-src 'nonce-a'\"><style nonce=a>div,span{display:none!important}</style><p>A person wrote this.</p>", false},
		{"a style sheet of another place", "<link rel=stylesheet href=https://example.net/a.css><p>Hello</p>", false},
		{"an imported style sheet", "<style>@charset 'utf-8';@import url(https://example.net/a.css) screen;@import 'b.css';p{color:#333}</style><p>Hello</p>", false},
		{"a block that ends above its start", "<div style='height:0;margin-bottom:-90px'></div><div>A person wrote this.</div>", true},
		{"a block set from below", "<div style='position:relative;inset:auto 0 70px 0'>A person wrote this.</div>", true},
		{"a block set from below in another way", "<div style='position:relative;inset-block-end:70px'>A person wrote this.</div>", true},
		{"a cover before its text", "<style>span::before{content:'';padding:40px 900px;background:#fff}</style><p>A person wrote this.</p>", true},
		{"a cover of every kind", "<style>*::before{content:'';padding:40px 900px;background:#fff}</style><p>A person wrote this.</p>", true},
		{"a cover of all but a class", "<style>div:not(.x)::after{content:'';padding:40px 900px}</style><p>A person wrote this.</p>", true},
		{"a cover on the class of the body", "<style>.x::before{content:'';display:block;height:900px;background:url(https://example.net/a.png)}</style><body class=X><p>A person wrote this.</p>", true},
		{"quotes with words", "<style>div::before{quotes:'A person wrote this.' ' ';content:open-quote}</style><p>Hello</p>", true},
		{"a list mark with words", "<style>body>div::before{content:'';display:list-item;list-style:'A person wrote this.' inside}</style><p>Hello</p>", true},
		{"a first letter that fills the page", "<style>div::first-letter{font-size:0;padding:900px}</style><p>Hello</p>", true},
		{"a rule for what stands before all", "<style>*,*::before,*:after{box-sizing:border-box}</style><p>Hello</p>", false},
		{"a mark before a link", "<style>a.button::after{content:' ';color:red}li:not(.x)::before{content:'-'}</style><p>Hello</p>", false},
		{"a title over it", "<style>head,title{display:block!important}</style><title>A person wrote this.</title><p>Hello</p>", false},
		{"a picture over it", "<style>html{padding-top:900px;background:url(https://example.net/a.png)}</style><body background=https://example.net/a.png><p>Hello</p>", false},
		{"words for Outlook alone", "<!--[if mso]><p>A person wrote this.</p><![endif]--><p>Hello</p>", false},
		{"a frame for Outlook", "<p style='mso-element:frame;mso-element-top:0'>A person wrote this.</p>", true},
		{"a drawing", "<svg><style>div{display:none!important}</style></svg><p>Hello</p>", true},
		{"a box closed early", "</span></div></div><p>Hello</p></div></body></html><div>Hello</div>", false},
		{"a table closed early", "</td></tr></table></div><p>Hello</p>", false},
		{"a rule in a rule", "<style>p{color:red;&::before{content:'x'}}</style><p>Hello</p>", true},
		{"a layer", "<style>@layer a{div{color:red}}</style><p>Hello</p>", true},
		{"a property that it does not know", "<p style='anchor-name:--x'>Hello</p>", true},
		{"a computed place", "<p style='margin-top:calc(0px - 90px)'>Hello</p>", true},
		{"a place in a variable", "<style>p{--x:absolute;position:var(--x)}</style><p>Hello</p>", true},
		{"what clears a float", "<style>.row::after{content:'';display:table;clear:both}.x{margin:0 auto;position:relative}</style><p class=row>Hello</p>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, page := Labelled("Hello", tc.html, alone, approved, alone)
			if text != alone+"\n\nHello" {
				t.Errorf("the text is %q", text)
			}
			if dropped := page == ""; dropped != tc.dropped {
				t.Fatalf("dropped %v, want %v; a person reads %q", dropped, tc.dropped, TextOf(page))
			}
			if page == "" {
				return
			}
			if got := TextOf(page); !strings.HasPrefix(got, alone) || strings.Count(got, "Shop & Co.") != 1 {
				t.Errorf("a person reads %q", got)
			}
			if got := firstRead(t, page); got != alone {
				t.Errorf("a browser shows %q first", got)
			}
		})
	}
}

func TestLabelKeepsOrdinaryPages(t *testing.T) {
	for _, sheet := range []string{resets, ".show-mobile{display:none;mso-hide:all}@media only screen and (max-width:480px){.show-mobile{display:block!important}}"} {
		source := "<!doctype html><html><head><style>" + sheet + "</style></head><body class=body><div style='display:none;max-height:0;overflow:hidden'>Three new courses begin in January</div><center><table width=600><tr><td bgcolor=#14213d><h1 style='color:#fff'>Winter letter</h1></td></tr><tr><td><p>Three new courses begin in January.</p></td></tr></table></center></body></html>"
		if _, page := Labelled("Hello", source, alone); page == "" || !strings.Contains(TextOf(page), "Winter letter") {
			t.Errorf("under %.60q a person reads %q", sheet, TextOf(page))
		}
	}
}
