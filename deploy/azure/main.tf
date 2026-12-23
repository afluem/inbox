module "server" {
  source = "../server"

  hostname      = var.hostname
  address       = azurerm_public_ip.server.ip_address
  relay_url     = var.relay_url
  settings      = var.settings
  inbox_version = var.inbox_version
  disks         = ["/dev/disk/azure/scsi1/lun0", "/dev/disk/azure/data/by-lun/0"]
}

resource "azurerm_resource_group" "inbox" {
  name     = "inbox"
  location = var.location
}

resource "azurerm_virtual_network" "inbox" {
  name                = "inbox"
  resource_group_name = azurerm_resource_group.inbox.name
  location            = azurerm_resource_group.inbox.location
  address_space       = ["10.25.0.0/24"]
}

resource "azurerm_subnet" "inbox" {
  name                 = "inbox"
  resource_group_name  = azurerm_resource_group.inbox.name
  virtual_network_name = azurerm_virtual_network.inbox.name
  address_prefixes     = ["10.25.0.0/24"]
}

resource "azurerm_network_security_group" "inbox" {
  name                = "inbox"
  resource_group_name = azurerm_resource_group.inbox.name
  location            = azurerm_resource_group.inbox.location

  security_rule {
    name                       = "public"
    priority                   = 100
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Tcp"
    source_address_prefix      = "Internet"
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_ranges    = ["25", "80", "443"]
  }

  dynamic "security_rule" {
    for_each = length(var.ssh_from) == 0 ? [] : [var.ssh_from]

    content {
      name                       = "ssh"
      priority                   = 110
      direction                  = "Inbound"
      access                     = "Allow"
      protocol                   = "Tcp"
      source_address_prefixes    = security_rule.value
      source_port_range          = "*"
      destination_address_prefix = "*"
      destination_port_range     = "22"
    }
  }
}

resource "azurerm_public_ip" "server" {
  name                = "inbox"
  resource_group_name = azurerm_resource_group.inbox.name
  location            = azurerm_resource_group.inbox.location
  allocation_method   = "Static"
  sku                 = "Standard"
}

resource "azurerm_network_interface" "server" {
  name                = "inbox"
  resource_group_name = azurerm_resource_group.inbox.name
  location            = azurerm_resource_group.inbox.location

  ip_configuration {
    name                          = "public"
    subnet_id                     = azurerm_subnet.inbox.id
    private_ip_address_allocation = "Dynamic"
    public_ip_address_id          = azurerm_public_ip.server.id
  }
}

resource "azurerm_network_interface_security_group_association" "server" {
  network_interface_id      = azurerm_network_interface.server.id
  network_security_group_id = azurerm_network_security_group.inbox.id
}

resource "azurerm_managed_disk" "mail" {
  name                 = "inbox-mail"
  resource_group_name  = azurerm_resource_group.inbox.name
  location             = azurerm_resource_group.inbox.location
  storage_account_type = "StandardSSD_LRS"
  create_option        = "Empty"
  disk_size_gb         = var.disk_gb

  lifecycle {
    prevent_destroy = true
  }
}

resource "azurerm_virtual_machine_data_disk_attachment" "mail" {
  managed_disk_id    = azurerm_managed_disk.mail.id
  virtual_machine_id = azurerm_linux_virtual_machine.server.id
  lun                = 0
  caching            = "None"
}

resource "azurerm_linux_virtual_machine" "server" {
  name                  = "inbox"
  resource_group_name   = azurerm_resource_group.inbox.name
  location              = azurerm_resource_group.inbox.location
  size                  = var.vm_size
  admin_username        = "inbox-admin"
  network_interface_ids = [azurerm_network_interface.server.id]
  custom_data           = base64encode(module.server.user_data)

  admin_ssh_key {
    username   = "inbox-admin"
    public_key = var.ssh_public_key
  }

  os_disk {
    caching              = "ReadWrite"
    storage_account_type = "StandardSSD_LRS"
  }

  source_image_reference {
    publisher = "Canonical"
    offer     = "ubuntu-26_04-lts"
    sku       = "server"
    version   = "latest"
  }

  depends_on = [azurerm_network_interface_security_group_association.server]
}
