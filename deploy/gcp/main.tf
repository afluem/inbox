locals {
  # Identity-Aware Proxy, for gcloud compute ssh --tunnel-through-iap:
  # https://cloud.google.com/iap/docs/using-tcp-forwarding
  iap = "35.235.240.0/20"
}

module "server" {
  source = "../server"

  hostname      = var.hostname
  address       = google_compute_address.server.address
  relay_url     = var.relay_url
  settings      = var.settings
  inbox_version = var.inbox_version
  disks         = ["/dev/disk/by-id/google-inbox-mail"]
}

resource "google_project_service" "compute" {
  service            = "compute.googleapis.com"
  disable_on_destroy = false
}

resource "google_compute_network" "inbox" {
  name                    = "inbox"
  auto_create_subnetworks = false

  depends_on = [google_project_service.compute]
}

resource "google_compute_subnetwork" "inbox" {
  name          = "inbox"
  network       = google_compute_network.inbox.id
  ip_cidr_range = "10.25.0.0/24"
}

resource "google_compute_firewall" "public" {
  name          = "inbox-public"
  network       = google_compute_network.inbox.id
  source_ranges = ["0.0.0.0/0"]

  allow {
    protocol = "tcp"
    ports    = ["25", "80", "443"]
  }
}

resource "google_compute_firewall" "ssh" {
  name          = "inbox-ssh"
  network       = google_compute_network.inbox.id
  source_ranges = concat([local.iap], var.ssh_from)

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }
}

resource "google_compute_address" "server" {
  name = "inbox"

  depends_on = [google_project_service.compute]
}

resource "google_compute_disk" "mail" {
  name                           = "inbox-mail"
  size                           = var.disk_gb
  type                           = "pd-balanced"
  create_snapshot_before_destroy = true

  depends_on = [google_project_service.compute]
}

resource "terraform_data" "user_data" {
  input = sha256(module.server.user_data)
}

resource "google_compute_instance" "server" {
  name         = "inbox"
  machine_type = var.machine_type

  boot_disk {
    initialize_params {
      image = "ubuntu-os-cloud/ubuntu-2604-lts-amd64"
      size  = 10
    }
  }

  attached_disk {
    source      = google_compute_disk.mail.id
    device_name = "inbox-mail"
  }

  network_interface {
    subnetwork = google_compute_subnetwork.inbox.id

    access_config {
      nat_ip = google_compute_address.server.address
    }
  }

  metadata = {
    user-data      = module.server.user_data
    enable-oslogin = "TRUE"
  }

  shielded_instance_config {
    enable_secure_boot = true
  }

  lifecycle {
    ignore_changes       = [boot_disk[0].initialize_params[0].image]
    replace_triggered_by = [terraform_data.user_data]
  }
}

resource "google_dns_record_set" "inbox" {
  for_each = var.dns_zone == "" ? {} : { for i, r in module.server.records : "${r.type}-${i}" => r }

  managed_zone = var.dns_zone
  name         = "${each.value.name}."
  type         = each.value.type
  ttl          = 300
  rrdatas      = [each.value.type == "MX" ? "${each.value.value}." : each.value.type == "TXT" ? "\"${each.value.value}\"" : each.value.value]
}
