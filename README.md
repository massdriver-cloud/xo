# xo - eXecution Orchestrator

`xo` is a small utility to facilitate communication between a Massdriver provisioner and the Massdriver platform.

Many of the capabilities here also exist in `mass`, the [Massdriver CLI](https://github.com/massdriver-cloud/mass). You should use `mass` locally for any interactions with the Massdriver platform. `xo` is only intended to be used within provisioners.

## Usage

### Pulling a Bundle

```bash
xo bundle pull
```

Used by the [initialization provisioner](https://github.com/massdriver-cloud/provisioner-init) to pull the bundle for all the subsequent steps.

### Managing Artifacts

This should be included in the provisioner script. Refer [Massdriver's offical provisioners](https://docs.massdriver.cloud/provisioners/overview) for examples.

```bash
xo artifact publish -d artifact_name -n "Artifact description" -f artifact.json
```

```bash
xo artifact delete -d artifact_name -n "Artifact description"
```

### Reporting Deployment Status

#### Deployment Started

This is handled automatically by the [initialization provisioner](https://github.com/massdriver-cloud/provisioner-init).

```bash
xo deployment provision start
```

```bash
xo deployment decommission start
```

#### Deployment Completed

This is handled automatically by Massdriver's workflow orchestrator.

```bash
xo deployment provision complete
```

```bash
xo deployment decommission complete
```

#### Deployment Failed

This is handled automatically by Massdriver's workflow orchestrator.

```bash
xo deployment provision fail
```

```bash
xo deployment decommission fail
```

### Reading and Writing the Stash

Reads and writes stash entries for the running deployment. `--scope instance` (the default) uses the deployment's instance, and `--scope deployment` uses the deployment itself.

```bash
xo stash set ansible/hosts '{"all": ["10.0.0.1"]}' --format json
xo stash get ansible/hosts | jq '.all'
xo stash list --scope deployment
xo stash delete ansible/hosts
```

`xo stash get` prints the value alone. It exits with code 2 when the key is not set or has expired, and 1 on any other error. `xo stash set` reads the value from stdin when it is `-`.
