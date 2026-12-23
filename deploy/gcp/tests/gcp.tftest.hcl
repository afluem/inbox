mock_provider "google" {
  mock_resource "google_compute_address" {
    defaults = { address = "192.0.2.10" }
  }
}

mock_provider "random" {}

variables {
  project  = "example"
  region   = "europe-west1"
  zone     = "europe-west1-b"
  hostname = "inbox.example.com"
}

run "server" {
  assert {
    condition     = strcontains(google_compute_instance.server.metadata["user-data"], "/dev/disk/by-id/google-${google_compute_instance.server.attached_disk[0].device_name}")
    error_message = "the server does not look for its disk"
  }

  assert {
    condition     = one(google_compute_firewall.public.allow).ports == tolist(["25", "80", "443"])
    error_message = "the open ports are not 25, 80 and 443"
  }

  assert {
    condition     = google_compute_firewall.ssh.source_ranges == toset(["35.235.240.0/20"])
    error_message = "SSH is open to more than Identity-Aware Proxy"
  }
}

run "writes_the_records" {
  variables {
    dns_zone = "example-com"
  }

  assert {
    condition     = google_dns_record_set.inbox["MX-1"].rrdatas == tolist(["10 inbox.example.com."]) && google_dns_record_set.inbox["TXT-2"].rrdatas == tolist(["\"v=DMARC1; p=quarantine\""])
    error_message = "Cloud DNS wants a dot after a name and quotes around text"
  }
}
