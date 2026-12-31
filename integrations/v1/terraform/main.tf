terraform {
  required_version = ">= 1.5"
}

# The broker injects the approved Terraform registry token only in the CLI
# environment. No secret variable, output, resource or data source is declared.
variable "project" {
  type    = string
  default = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
}

variable "environment" {
  type    = string
  default = "local"
}

output "scope" {
  value = "${var.project}/${var.environment}"
}
