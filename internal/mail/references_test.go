package mail

import (
	"slices"
	"testing"
)

func TestReferences(t *testing.T) {
	loads := func(list ...string) (out []Reference) {
		for _, u := range list {
			out = append(out, Reference{URL: u, Loads: true})
		}
		return out
	}
	for source, want := range map[string][]Reference{
		`<a href="https://a.example/x?y=1">Read <b>it</b></a> <a href="#top">Up</a>`:                      {{URL: "https://a.example/x?y=1", Text: "Read it"}},
		`<img src="https://a.example/p.png?d=1"><img src="cid:logo"><img src="data:image/png;base64,AA">`: loads("https://a.example/p.png?d=1"),
		`<img src="//a.example/p.png">`:                                                             loads("https://a.example/p.png"),
		`<img src="\\a.example\p.png">`:                                                             loads("https://a.example/p.png"),
		`<img srcset="https://a.example/1.png 1x, https://a.example/2.png 2x">`:                     loads("https://a.example/1.png", "https://a.example/2.png"),
		`<td background=https://a.example/b.png>`:                                                   loads("https://a.example/b.png"),
		`<p style="background:url('https://a.example/b')">`:                                         loads("https://a.example/b"),
		`<p style="background:ur\6c(https://a.example/b)">`:                                         loads("https://a.example/b"),
		`<p style="background:url(/**/https://a.example/b)">`:                                       loads("https://a.example/b"),
		`<style>@import "https://a.example/s.css"; p{background:url(https://a.example/b)}</style>`:  loads("https://a.example/s.css", "https://a.example/b"),
		`<link rel=stylesheet href="https://a.example/s.css">`:                                      loads("https://a.example/s.css"),
		`<base href="https://a.example/">`:                                                          loads("https://a.example/"),
		`<form action="https://a.example/f"><button formaction="https://a.example/g">`:              loads("https://a.example/f", "https://a.example/g"),
		`<iframe src="https://a.example/"></iframe><video poster="https://a.example/v">`:            loads("https://a.example/", "https://a.example/v"),
		`<svg><image href="https://a.example/i"/><use xlink:href="https://a.example/u"/></svg>`:     loads("https://a.example/i", "https://a.example/u"),
		`<meta http-equiv=refresh content="0; url=https://a.example/r">`:                            loads("https://a.example/r"),
		`<!--[if mso]><v:fill src="https://a.example/m"/><![endif]--><!-- https://a.example/ -->`:   loads("https://a.example/m"),
		`<a href="https://a.example/" ping="https://b.example/p">x</a>`:                             {{URL: "https://a.example/", Text: "x"}, {URL: "https://b.example/p", Loads: true}},
		`<p title="https://a.example/">Hello https://a.example/</p><img src="logo.png" alt="Logo">`: nil,
		`<img src="file://a.example/share/x.png">`:                                                  loads("file://a.example/share/x.png"),
		`<p unknown="https://a.example/z">`:                                                         loads("https://a.example/z"),
	} {
		got := References(source)
		if !slices.Equal(got, want) {
			t.Errorf("%s\n got %+v\nwant %+v", source, got, want)
		}
	}
}

func TestKind(t *testing.T) {
	for content, want := range map[string]string{
		"hello": "", "\x00\x01": "", "%PDF-1.7": "application/pdf", " <!doctype html><p>": "text/html", "BEGIN:VCALENDAR\r\n": "text/calendar",
		"\xef\xbb\xbfbegin:vcalendar": "text/calendar", "<svg onload=x>": "image/svg+xml", "<?xml version='1.0'?><svg>": "image/svg+xml", "MZ\x90": "application/x-executable", "#!/bin/sh": "application/x-executable",
	} {
		if got := Kind([]byte(content)); got != want {
			t.Errorf("Kind(%q) = %q, want %q", content, got, want)
		}
	}
}
