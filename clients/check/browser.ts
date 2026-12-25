#!/usr/bin/env node
import { logIn } from "./instance.ts";

/** Stands in for the browser of a person who lets an example connect: BROWSER names it. */
const asked = new URL(process.argv[2] ?? "");
const { CHECK_EMAIL = "", CHECK_PASSWORD = "" } = process.env;
const person = await logIn(asked.origin, CHECK_EMAIL, CHECK_PASSWORD);
const page = await person("GET", asked.pathname + asked.search);
if (!page.startsWith("/authorize?")) throw new Error(`the instance shows ${page}`);
const { response_type: _, ...request } = Object.fromEntries(asked.searchParams);
const { redirect_to } = await person("POST", "/v1/consent", { ...request, allow: true, access: "read", inboxes: [] });
const answer = await fetch(redirect_to);
if (!answer.ok) throw new Error(`the example answered ${answer.status}`);
