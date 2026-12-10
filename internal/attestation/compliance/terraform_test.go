package compliance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xo/internal/attestation/compliance"
)

var terraformFixture = map[string]string{
	"bundle/src/main.tf": `terraform {
  required_version = ">= 1.6"
}

resource "aws_s3_bucket" "main" {
  bucket = "example"

  tags = {
    Name = "example"
  }
}

data "aws_iam_policy_document" "p" {
  statement {
    actions = ["s3:GetObject"]
  }
}

module "db" {
  source   = "./modules/db"
  for_each = toset(["a"])
}
`,
	"bundle/src/override.tf": `resource "aws_s3_bucket" "main" {
  force_destroy = true
}
`,
	"bundle/src/topic.tf": `resource "aws_sns_topic" "t" {}
`,
	"bundle/src/topic.tofu": `

resource "aws_sns_topic" "t" {
  name = "t"
}
`,
	"bundle/src/queue.tf.json": `{
  "resource": {
    "aws_sqs_queue": {
      "q": {"name": "q"}
    }
  }
}
`,
	"bundle/src/broken.tf": `resource "aws_iam_role" "r" {
  name = "r"
}

resource "aws_iam_role" "s" {
  name =
`,
	"bundle/src/modules/db/db.tf": `variable "name" {}

resource "aws_db_instance" "this" {
  identifier = var.name
}
`,
	"bundle/src/.terraform/modules/modules.json": `{"Modules":[
  {"Key":"","Source":"","Dir":"."},
  {"Key":"db","Source":"./modules/db","Dir":"modules/db"},
  {"Key":"vpc","Source":"registry.opentofu.org/example/vpc/aws","Version":"1.0.0","Dir":".terraform/modules/vpc"},
  {"Key":"vpc.subnets","Source":"./modules/subnets","Dir":".terraform/modules/vpc/modules/subnets"},
  {"Key":"outside","Source":"../../shared","Dir":"../../shared"}
]}`,
	"bundle/src/.terraform/modules/vpc/modules/subnets/main.tf": `resource "aws_subnet" "this" {
  count = 2
}
`,
	"shared/main.tf": `resource "aws_kms_key" "k" {}
`,
}

func TestLocateTerraform(t *testing.T) {
	root := t.TempDir()
	for name, content := range terraformFixture {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	addresses := []string{
		"aws_s3_bucket.main",
		"data.aws_iam_policy_document.p",
		`module.db["a"].aws_db_instance.this`,
		"aws_sns_topic.t",
		"aws_sqs_queue.q",
		"aws_iam_role.r",
		`module.vpc.module.subnets.aws_subnet.this[1]`,
		"module.outside.aws_kms_key.k",
		"aws_missing.nope",
		"module.db",
		`aws_s3_bucket.main["unterminated]`,
	}
	var records []string
	for i, address := range addresses {
		record, _ := json.Marshal(map[string]any{
			"check_id": "CKV_" + string(rune('A'+i)), "check_name": "check", "check_result": map[string]string{"result": "FAILED"},
			"repo_file_path": "/tfplan.json", "file_line_range": []int{144, 235}, "resource_address": address,
		})
		records = append(records, string(record))
	}
	p, err := compliance.FromCheckovJSON([]byte(`{"check_type":"terraform_plan","results":{"failed_checks":[` + strings.Join(records, ",") + `]},"summary":{"checkov_version":"3.2.530"}}`))
	if err != nil {
		t.Fatal(err)
	}

	located, err := p.LocateTerraform(filepath.Join(root, "bundle", "src"), filepath.Join(root, "bundle"))
	if err != nil {
		t.Fatal(err)
	}
	if located != 7 {
		t.Errorf("located %d results, want 7", located)
	}

	want := []string{
		"src/main.tf:5-11",
		"src/main.tf:13-17",
		"src/modules/db/db.tf:3-5",
		"src/topic.tofu:3-5",
		"src/queue.tf.json:4",
		"src/broken.tf:1-3",
		"src/.terraform/modules/vpc/modules/subnets/main.tf:1-3",
		"tfplan.json:144-235",
		"tfplan.json:144-235",
		"tfplan.json:144-235",
		"tfplan.json:144-235",
	}
	for i, r := range p.Results.Runs[0].Results {
		pl := r.Locations[0].PhysicalLocation
		got := pl.ArtifactLocation.URI + ":" + itoa(pl.Region.StartLine)
		if pl.Region.EndLine != 0 {
			got += "-" + itoa(pl.Region.EndLine)
		}
		if got != want[i] {
			t.Errorf("%s: located at %s, want %s", addresses[i], got, want[i])
		}
	}
}

func TestLocateTerraform_NoModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte("resource \"aws_s3_bucket\" \"main\" {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := compliance.FromCheckovJSON([]byte(`{"check_type":"terraform_plan","results":{"failed_checks":[` +
		`{"check_id":"CKV_1","check_name":"a","check_result":{"result":"FAILED"},"repo_file_path":"/tfplan.json","resource":"aws_s3_bucket.main"},` +
		`{"check_id":"CKV_2","check_name":"b","check_result":{"result":"FAILED"},"resource":"module.db.aws_db_instance.this"}]},"summary":{"checkov_version":"3.2.530"}}`))
	if err != nil {
		t.Fatal(err)
	}
	located, err := p.LocateTerraform(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	if located != 1 {
		t.Errorf("located %d results, want 1", located)
	}
	results := p.Results.Runs[0].Results
	if pl := results[0].Locations[0].PhysicalLocation; pl.ArtifactLocation.URI != "main.tf" || pl.Region.StartLine != 1 {
		t.Errorf("located at %+v, want main.tf:1", pl)
	}
	if pl := results[1].Locations[0].PhysicalLocation; pl != nil {
		t.Errorf("located at %+v, want no file", pl)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
