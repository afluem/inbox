mock_provider "azurerm" {
  mock_resource "azurerm_public_ip" {
    defaults = { id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/inbox/providers/Microsoft.Network/publicIPAddresses/inbox", ip_address = "192.0.2.10" }
  }

  mock_resource "azurerm_subnet" {
    defaults = { id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/inbox/providers/Microsoft.Network/virtualNetworks/inbox/subnets/inbox" }
  }

  mock_resource "azurerm_network_interface" {
    defaults = { id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/inbox/providers/Microsoft.Network/networkInterfaces/inbox" }
  }

  mock_resource "azurerm_network_security_group" {
    defaults = { id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/inbox/providers/Microsoft.Network/networkSecurityGroups/inbox" }
  }

  mock_resource "azurerm_managed_disk" {
    defaults = { id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/inbox/providers/Microsoft.Compute/disks/inbox-mail" }
  }

  mock_resource "azurerm_linux_virtual_machine" {
    defaults = { id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/inbox/providers/Microsoft.Compute/virtualMachines/inbox" }
  }
}

mock_provider "random" {}

variables {
  subscription_id = "00000000-0000-0000-0000-000000000000"
  location        = "westeurope"
  hostname        = "inbox.example.com"
  ssh_public_key  = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIL+fGo/FWR8A3AArI4VETiwZTyRTzLRp46xhauzd5uR6 example"
}

run "server" {
  command = plan

  assert {
    condition     = one(azurerm_network_security_group.inbox.security_rule).destination_port_ranges == toset(["25", "80", "443"])
    error_message = "the open ports are not 25, 80 and 443"
  }

  assert {
    condition     = strcontains(base64decode(azurerm_linux_virtual_machine.server.custom_data), "export INBOX_HOSTNAME='inbox.example.com'")
    error_message = "the server does not know its name"
  }

  assert {
    condition     = azurerm_virtual_machine_data_disk_attachment.mail.lun == 0
    error_message = "the disk is not where the server looks for it"
  }
}
