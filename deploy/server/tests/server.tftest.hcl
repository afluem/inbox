variables {
  hostname      = "inbox.example.com"
  address       = "192.0.2.10"
  relay_url     = ""
  settings      = {}
  inbox_version = ""
  disks         = ["/dev/sdf"]
}

run "receives_only" {
  assert {
    condition     = strcontains(output.user_data, "export INBOX_HOSTNAME='inbox.example.com'")
    error_message = "the server does not know its name"
  }

  assert {
    condition     = !strcontains(output.user_data, "INBOX_RELAY_URL='")
    error_message = "a relay nobody set reaches the server, so the console could not change it"
  }

  assert {
    condition     = output.records[0].value == "192.0.2.10" && output.records[1].value == "10 inbox.example.com"
    error_message = "the records do not lead to the server"
  }

  assert {
    condition     = endswith(output.setup_url, random_password.setup_code.result) && strcontains(output.user_data, "export INBOX_SETUP_CODE='${random_password.setup_code.result}'")
    error_message = "the link that creates the account has another code than the server"
  }
}

run "quotes_what_a_shell_would_read" {
  variables {
    relay_url = "smtp://user:it's$(id)@smtp.example.com:587"
  }

  assert {
    condition     = strcontains(output.user_data, "export INBOX_RELAY_URL='smtp://user:it'\\''s$(id)@smtp.example.com:587'")
    error_message = "a setting can run a command on the server"
  }
}

run "publishes_spf_when_it_delivers_itself" {
  variables {
    relay_url = "direct"
  }

  assert {
    condition     = contains([for r in output.records : r.value], "v=spf1 a:inbox.example.com -all")
    error_message = "there is no SPF record"
  }
}

run "refuses_an_address_as_name" {
  command = plan

  variables {
    hostname = "192.0.2.10"
  }

  expect_failures = [var.hostname]
}
