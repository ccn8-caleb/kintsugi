# The providers whose resource types the scanner knows (see main.go). The
# generator always takes each provider's newest release within these
# constraints; raise a major version here when one is released.
terraform {
  required_providers {
    aws     = { source = "hashicorp/aws", version = ">= 6.0" }
    azurerm = { source = "hashicorp/azurerm", version = ">= 4.0" }
    azuread = { source = "hashicorp/azuread", version = ">= 3.0" }
    google  = { source = "hashicorp/google", version = ">= 6.0" }
    random  = { source = "hashicorp/random", version = ">= 3.0" }
    null    = { source = "hashicorp/null", version = ">= 3.0" }
    tls     = { source = "hashicorp/tls", version = ">= 4.0" }
    time    = { source = "hashicorp/time", version = ">= 0.9" }
    local   = { source = "hashicorp/local", version = ">= 2.0" }
  }
}
