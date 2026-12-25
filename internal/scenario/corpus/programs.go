package corpus

import (
	"html"
	"strings"
)

// Answer is an answer in a conversation, as its writer typed it. Wrote is the
// line that a program puts over what it quotes, Fields are the four names
// that Outlook puts there in the language of the writer, and Sent the date it
// gives. RightToLeft is for Arabic, Hebrew and Persian.
type Answer struct {
	Name, Language    string
	From, To, Subject string
	Text, Signature   string
	Wrote, Before     string
	Fields            []string
	Sent              string
	RightToLeft       bool `toml:"right_to_left"`
}

// program writes an answer the way a mail program does, and answers what a
// person sees in it.
type program struct {
	name, title string
	write       func(a Answer, l *Letter) string
}

var programs = []program{
	{"gmail", "Gmail", gmail},
	{"outlook", "Outlook", outlook},
	{"outlook-web", "Outlook on the web", outlookWeb},
	{"apple-mail", "Apple Mail", appleMail},
	{"thunderbird", "Thunderbird", thunderbird},
	{"terminal", "a terminal", terminal},
}

func (a Answer) by(p program) Mail {
	m := Mail{Name: a.Name + "-" + p.name, Kind: "answers from " + p.title, Language: a.Language}
	m.From, m.To, m.Subject = a.From, a.To, "Re: "+a.Subject
	m.Sees = p.write(a, &m.Letter)
	m.Headers = append(m.Headers, "In-Reply-To: <"+a.Name+"@example.net>", "References: <"+a.Name+"@example.net>")
	return m
}

func (a Answer) direction() string {
	if a.RightToLeft {
		return "rtl"
	}
	return "ltr"
}

func inLines(text, before, empty, after string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		if b.WriteString(before); line == "" {
			b.WriteString(empty)
		} else {
			b.WriteString(html.EscapeString(line))
		}
		b.WriteString(after)
	}
	return b.String()
}

func (a Answer) divs(text string) string { return inLines(text, "<div>", "<br>", "</div>") }

// fields answers the lines that Outlook puts over what it quotes.
func (a Answer) fields() [][2]string {
	names := a.Fields
	if len(names) == 0 {
		names = []string{"From", "Sent", "To", "Subject"}
	}
	return [][2]string{{names[0] + ":", a.To}, {names[1] + ":", a.Sent}, {names[2] + ":", a.From}, {names[3] + ":", a.Subject}}
}

func quoted(text string) string {
	return "> " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n> ") + "\n"
}

// answered is what a person sees where the answer stands over what it
// answers.
func (a Answer) answered(over string) string {
	return strings.Join([]string{a.Text, a.Signature, over, a.Before}, "\n")
}

func gmail(a Answer, l *Letter) string {
	l.Encoding = quotedPrintable
	l.Plain = strings.TrimSpace(a.Text) + "\n\n-- \n" + strings.TrimSpace(a.Signature) + "\n\n\n" + a.Wrote + "\n\n" + quoted(a.Before)
	l.HTML = "<div dir=\"" + a.direction() + "\">" + a.divs(a.Text) + "<div><br clear=\"all\"></div><br><span class=\"gmail_signature_prefix\">-- </span><br><div dir=\"" + a.direction() +
		"\" class=\"gmail_signature\" data-smartmail=\"gmail_signature\"><div dir=\"" + a.direction() + "\">" + a.divs(a.Signature) + "</div></div></div><br><div class=\"gmail_quote gmail_quote_container\"><div dir=\"" + a.direction() +
		"\" class=\"gmail_attr\">" + html.EscapeString(a.Wrote) + "<br></div><blockquote class=\"gmail_quote\" style=\"margin:0px 0px 0px 0.8ex;border-left:1px solid rgb(204,204,204);padding-left:1ex\"><div dir=\"" +
		a.direction() + "\">" + a.divs(a.Before) + "</div>\n</blockquote></div>\n"
	return a.answered(a.Wrote)
}

const wordSheet = `<html xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:w="urn:schemas-microsoft-com:office:word" xmlns:m="http://schemas.microsoft.com/office/2004/12/omml" xmlns="http://www.w3.org/TR/REC-html40"><head><meta http-equiv=Content-Type content="text/html; charset=utf-8"><meta name=Generator content="Microsoft Word 15 (filtered medium)"><!--[if !mso]><style>v\:* {behavior:url(#default#VML);}
o\:* {behavior:url(#default#VML);}
w\:* {behavior:url(#default#VML);}
.shape {behavior:url(#default#VML);}
</style><![endif]--><style><!--
/* Font Definitions */
@font-face
	{font-family:"Cambria Math";
	panose-1:2 4 5 3 5 4 6 3 2 4;}
@font-face
	{font-family:Calibri;
	panose-1:2 15 5 2 2 2 4 3 2 4;}
/* Style Definitions */
p.MsoNormal, li.MsoNormal, div.MsoNormal
	{margin:0cm;
	font-size:11.0pt;
	font-family:"Calibri",sans-serif;
	mso-ligatures:standardcontextual;
	mso-fareast-language:EN-US;}
a:link, span.MsoHyperlink
	{mso-style-priority:99;
	color:#0563C1;
	text-decoration:underline;}
span.EmailStyle17
	{mso-style-type:personal-reply;
	font-family:"Calibri",sans-serif;
	color:windowtext;}
.MsoChpDefault
	{mso-style-type:export-only;
	font-size:10.0pt;
	mso-ligatures:none;}
@page WordSection1
	{size:612.0pt 792.0pt;
	margin:70.85pt 3.0cm 70.85pt 3.0cm;}
div.WordSection1
	{page:WordSection1;}
--></style><!--[if gte mso 9]><xml>
<o:shapedefaults v:ext="edit" spidmax="1026" />
</xml><![endif]--><!--[if gte mso 9]><xml>
<o:shapelayout v:ext="edit">
<o:idmap v:ext="edit" data="1" />
</o:shapelayout></xml><![endif]--></head><body lang=EN-US link="#0563C1" vlink="#954F72" style='word-wrap:break-word'><div class=WordSection1>`

func outlook(a Answer, l *Letter) string {
	l.Encoding = "base64"
	l.Headers = []string{"X-Mailer: Microsoft Outlook 16.0", "Thread-Index: AdnQz3JmZ2VuZXJhdGVkZm9ydGVzdA==", "Content-Language: en-us", "X-MS-Has-Attach:"}
	paragraph := "<p class=MsoNormal><span style='mso-fareast-language:EN-US'>"
	if a.RightToLeft {
		paragraph = "<p class=MsoNormal dir=RTL style='text-align:right;direction:rtl;unicode-bidi:embed'><span lang=AR-SA style='mso-fareast-language:EN-US'>"
	}
	write := func(text string) string { return inLines(text, paragraph, "&nbsp;", "<o:p></o:p></span></p>\n") }
	var over, head strings.Builder
	head.WriteString("<div><div style='border:none;border-top:solid #E1E1E1 1.0pt;padding:3.0pt 0cm 0cm 0cm'><p class=MsoNormal>")
	for i, f := range a.fields() {
		if i > 0 {
			head.WriteString("<br>")
		}
		head.WriteString("<b><span lang=EN-US style='mso-ligatures:none'>" + html.EscapeString(f[0]) + "</span></b><span lang=EN-US style='mso-ligatures:none'> " + html.EscapeString(f[1]) + " </span>")
		over.WriteString(f[0] + " " + f[1] + "\n")
	}
	head.WriteString("<o:p></o:p></p></div></div>\n")
	l.Plain = strings.TrimSpace(a.Text) + "\n\n" + a.Signature + "\n\n" + over.String() + "\n" + a.Before
	l.HTML = wordSheet + write(a.Text) + "<p class=MsoNormal><o:p>&nbsp;</o:p></p>\n" + write(a.Signature) + "<p class=MsoNormal><o:p>&nbsp;</o:p></p>\n" + head.String() + "<p class=MsoNormal><o:p>&nbsp;</o:p></p>\n" + write(a.Before) + "</div></body></html>"
	return a.answered(over.String())
}

func outlookWeb(a Answer, l *Letter) string {
	l.Encoding = quotedPrintable
	const font = "font-family: Aptos, Aptos_EmbeddedFont, Aptos_MSFontService, Calibri, Helvetica, sans-serif; font-size: 12pt; color: rgb(0, 0, 0);"
	write := func(text string) string {
		return inLines(text, "<div class=\"elementToProof\" dir=\""+a.direction()+"\" style=\""+font+"\">\n", "<br>", "</div>\n")
	}
	var over, head strings.Builder
	for i, f := range a.fields() {
		if i > 0 {
			head.WriteString("<br>\n")
		}
		head.WriteString("<b>" + html.EscapeString(f[0]) + "</b> " + html.EscapeString(f[1]))
		over.WriteString(f[0] + " " + f[1] + "\n")
	}
	l.Plain = strings.TrimSpace(a.Text) + "\n\n" + a.Signature + "\n________________________________\n" + over.String() + "\n" + a.Before
	l.HTML = "<html>\n<head>\n<meta http-equiv=\"Content-Type\" content=\"text/html; charset=utf-8\">\n<style type=\"text/css\" style=\"display:none;\"> P {margin-top:0;margin-bottom:0;} </style>\n</head>\n<body dir=\"" + a.direction() + "\">\n" +
		write(a.Text) + "<div id=\"Signature\" class=\"elementToProof\">\n" + write(a.Signature) + "</div>\n<div id=\"appendonsend\"></div>\n<hr style=\"display:inline-block;width:98%\" tabindex=\"-1\">\n<div id=\"divRplyFwdMsg\" dir=\"" +
		a.direction() + "\"><font face=\"Calibri, sans-serif\" style=\"font-size:11pt\" color=\"#000000\">" + head.String() + "</font>\n<div>&nbsp;</div>\n</div>\n<div>" + a.divs(a.Before) + "</div>\n</body>\n</html>\n"
	return a.answered(over.String())
}

func appleMail(a Answer, l *Letter) string {
	l.Encoding = quotedPrintable
	l.Headers = []string{"X-Mailer: Apple Mail (2.3826.300.87.4.3)", "X-Universally-Unique-Identifier: 5B0C5E2E-6F7C-4E0C-9C39-6C1B2C8E9F11"}
	l.Plain = strings.TrimSpace(a.Text) + "\n\n" + a.Signature + "\n\n" + a.Wrote + "\n\n" + quoted(a.Before)
	first, rest, _ := strings.Cut(strings.TrimSpace(a.Text), "\n")
	l.HTML = "<html aria-label=\"message body\"><head><meta http-equiv=\"content-type\" content=\"text/html; charset=utf-8\"></head><body dir=\"" + a.direction() +
		"\" style=\"overflow-wrap: break-word; -webkit-nbsp-mode: space; line-break: after-white-space;\">" + html.EscapeString(first) + a.divs(rest) + "<br id=\"lineBreakAtBeginningOfSignature\"><div>\n<meta charset=\"UTF-8\"><div dir=\"" +
		a.direction() + "\" style=\"caret-color: rgb(0, 0, 0); color: rgb(0, 0, 0); letter-spacing: normal; text-align: start; text-indent: 0px; text-transform: none; white-space: normal; word-spacing: 0px; -webkit-text-stroke-width: 0px; text-decoration: none;\">" +
		a.divs(a.Signature) + "</div>\n</div>\n<div><br><blockquote type=\"cite\"><div>" + html.EscapeString(a.Wrote) + "</div><br class=\"Apple-interchange-newline\"><div>" + a.divs(a.Before) + "</div></blockquote></div><br></body></html>"
	return a.answered(a.Wrote)
}

func thunderbird(a Answer, l *Letter) string {
	l.Encoding = "8bit"
	l.Headers = []string{"User-Agent: Mozilla Thunderbird", "Content-Language: en-US"}
	l.Plain = a.Wrote + "\n" + quoted(a.Before) + "\n" + a.Text + "\n\n-- \n" + a.Signature
	l.HTML = "<!DOCTYPE html>\n<html>\n  <head>\n    <meta http-equiv=\"Content-Type\" content=\"text/html; charset=UTF-8\">\n  </head>\n  <body text=\"#000000\" bgcolor=\"#FFFFFF\" dir=\"" + a.direction() + "\">\n    <div class=\"moz-cite-prefix\">" +
		html.EscapeString(a.Wrote) + "<br>\n    </div>\n    <blockquote type=\"cite\" cite=\"mid:earlier@mail.example\">\n" + inLines(a.Before, "      <p>", "<br>", "</p>\n") + "    </blockquote>\n" +
		inLines(a.Text, "    <p>", "<br>", "</p>\n") + "    <pre class=\"moz-signature\" cols=\"72\">-- \n" + html.EscapeString(strings.TrimSpace(a.Signature)) + "</pre>\n  </body>\n</html>\n"
	return strings.Join([]string{a.Wrote, a.Before, a.Text, a.Signature}, "\n")
}

func terminal(a Answer, l *Letter) string {
	l.Headers = []string{"User-Agent: Mutt/2.2.13 (2024-03-09)"}
	l.Plain = a.Wrote + "\n" + quoted(a.Before) + "\n" + wrapped(strings.TrimSpace(a.Text), 72) + "\n\n-- \n" + strings.TrimSpace(a.Signature) + "\n"
	return strings.Join([]string{a.Wrote, a.Before, a.Text, a.Signature}, "\n")
}

// wrapped breaks the lines of a text at a width, between words.
func wrapped(text string, width int) string {
	var b strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		n := 0
		for i, w := range strings.Fields(line) {
			size := len([]rune(w))
			switch {
			case i > 0 && n+1+size > width:
				b.WriteString("\n")
				n = 0
			case i > 0:
				b.WriteString(" ")
				n++
			}
			b.WriteString(w)
			n += size
		}
		b.WriteString("\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}
