terraform {
  required_version = ">= 1.9"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 7.0"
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

provider "google" {
  project = var.project_id
  region  = var.region
}
