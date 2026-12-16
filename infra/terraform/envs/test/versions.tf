terraform {
  required_version = ">= 1.9"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 7.0"
    }
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
  }

  # bucket 依 project 而異，init 時給：terraform init -backend-config="bucket=<project>-tfstate"
  backend "gcs" {
    prefix = "envs/test"
  }
}

# 憑證從環境變數 CLOUDFLARE_API_TOKEN 讀取（不寫進檔案）：
#   . ~/.config/twitterlike-cloudflare.env
provider "cloudflare" {}

provider "google" {
  project = var.project_id
  region  = var.region
}
