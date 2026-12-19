[日本語](building-application-packages.md) | **English**

# Building application packages

To distribute an application to Margo devices, you need to describe "what it is, how to install it, which devices it runs on, and what can be configured" in a form that any management server (Workload Fleet Manager, the side that distributes applications) can read. The container for that description is the application package (Application Package). Once you build an application in this form, you can deploy it from any Margo-conformant management server.

This document is for application developers who want to build their own applications that run on Margo Playground. It explains how to write a package by reading the sample `margo.yaml` line by line, and covers how to build the components (Compose Archive, Helm chart, container image) and publish them to the registry. The samples are in `packages/`, and `deploy/40-publish-samples.sh` is the model for publishing.

## What an application package is

At the heart of an application package is `margo.yaml`, called the application description (Application Description) ([Application Description](https://docs.margo.org/specification/applications/application-description/#top-level-attributes)). Resource files such as an icon and a description are added to it.

The application itself (the container definitions or the Helm chart), however, is not in the package. It is published separately as components, and `margo.yaml` only points to where they are. There are two kinds of component: Compose Archives (built with `margo-gateway push-compose`) and Helm charts (Chart API v2).

The publishing destination is this demo's Margo registry, `192.168.150.1:5050`. A single registry serves both as the application registry, which holds packages, and as the component registry, which holds components. The following diagram shows the flow from building an application to its arrival on a device.

```mermaid
flowchart LR
  subgraph dev["Application developer"]
    y["Write margo.yaml and<br/>resources/"]
    c["Build Compose components<br/>or a Helm chart"]
  end
  subgraph reg["Registry :5050"]
    rc["margo/components/*<br/>margo/charts/*"]
    ra["margo/apps/*"]
  end
  c -->|"1. push-compose / helm push"| rc
  y -->|"2. margo-gateway publish"| ra
  ra -->|"3. Register in the catalog<br/>POST /wfm/v1/catalog"| cat["Management server catalog"]
  cat -->|"4. Deploy"| devc["Device"]
  devc -->|"Fetch components"| rc
```

Proceed in the order of the numbers in the diagram. First, push the components (Compose Archives or Helm charts) to the registry ([Compose Component Registry](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-component-registry)). Next, push `margo.yaml` and the resources as a package, tagged with `metadata.version` ([Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)).

Then register it in the management server's catalog. The management server fetches the package and validates it ([Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)). Finally, deploy it with the UI wizard or the northbound REST API ([Deployments](../references/north-api.en.md#deployments)).

Note that it is the device itself that fetches the components. The management server passes only the location of the components, and the device fetches their contents directly from the registry.

## Package layout

All the samples use the following directory layout.

```text
packages/<app>/
├── package/
│   ├── margo.yaml               Application Description (required)
│   └── resources/
│       ├── icon.svg             Icon
│       ├── description.md       Description (Markdown)
│       ├── release-notes.md     Release notes
│       └── license.md           License
├── components/<component>/      Contents of the Compose Archive (compose.yaml and supporting files)
└── charts/<chart>/              Helm chart (Chart API v2)
```

The contents of `package/` are published as the application package, and the contents of `components/` and `charts/` are published as components.

There are three samples, each with a different focus. `hello-world` is the smallest example, with a single Compose component; it teaches parameters, choices, and a port that cannot change after installation (immutable). `line-monitor` has both Compose (two components) and Helm; it teaches component order and `wait`, `env_file`, vendor extensions, and how to pass the same parameter to both Compose and Helm. `vision-inspector` is a Compose example that teaches placement conditioned on a child device (with a camera).

When publishing, `deploy/40-publish-samples.sh` also builds new versions from these (Hello World 1.1.0 and Line Monitor 2.2.0). They are there so you can try upgrades and staged rollouts.

The `metadata.catalog.organization` of Line Monitor and Vision Inspector names fictional vendors (Kaizen Analytics and OptiSense Vision).

## Reading margo.yaml

From here, we read `packages/hello-world/package/margo.yaml` from top to bottom. First, here is a map of the whole file.

```mermaid
flowchart TB
  ad["margo.yaml<br/>(Application Description)"] --> meta["metadata<br/>name, version, catalog information"]
  ad --> dp["deploymentProfiles<br/>(one per Compose or Helm)"]
  ad --> par["parameters<br/>(values and targets)"]
  ad --> conf["configuration<br/>(form fields and validation rules)"]
  dp --> comp["components<br/>(component locations and order)"]
  dp --> pc["placementConstraints<br/>(conditions for eligible devices)"]
  meta --> res["resources/<br/>icon, description, license"]
```

Broadly, the file has three parts: `metadata`, which says what the application is; `deploymentProfiles`, which says how to install it; and `parameters` and `configuration`, which say what can be configured.

### Application name and catalog information

The file begins with the application's identity and the information shown in the catalog ([Metadata Attributes](https://docs.margo.org/specification/applications/application-description/#metadata-attributes), [Catalog Attributes](https://docs.margo.org/specification/applications/application-description/#catalog-attributes)).

```yaml
apiVersion: v1
id: com-margo-demo-hello-world
metadata:
  name: Hello World
  description: A minimal Margo application deployed as a Compose component.
  version: "1.0.0"
  catalog:
    application:
      icon: ./resources/icon.svg
      tagline: Greets the plant floor — the smallest possible Margo workload.
      descriptionFile: ./resources/description.md
      releaseNotes: ./resources/release-notes.md
      licenseFile: ./resources/license.md
      site: https://margo.org
      tags: ["demo", "getting-started"]
    author:
      - name: Margo Connect Japan User Group
        email: demo@margo.demo
    organization:
      - name: Margo Demo Applications
        site: https://margo.org
```

`id` identifies the application and is written with lowercase letters, digits, and hyphens. `metadata.version` is the application's version. It must match the registry tag you publish with; if it does not, the management server refuses to register the package.

Under `catalog.application`, write the information shown on the catalog screen. The icon and description point to files in `./resources/` by relative path. `organization` is the providing company and is shown as the vendor name in the catalog.

### Deployment profiles and components

Next is how the application is installed. In `deploymentProfiles`, write one profile per method, Compose or Helm ([DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes)).

```yaml
deploymentProfiles:
  - key: margo.org/deployment/compose
    id: hello-world-compose
    description: Single container web page. Requires an amd64 or arm64 CPU and 0.5 GiB of memory.
    components:
      - name: hello-web
        properties:
          repository: oci://${REGISTRY}/margo/components/hello-web
          revision: 1.0.0
          wait: true
          timeout: 3m0s
```

`key` is the method: `margo.org/deployment/compose` for Compose and `margo.org/deployment/helm` for Helm. `id` becomes the name you use to choose the profile when deploying.

`components` lists the components. The device installs them in the order written here. In `properties`, `repository` is the location of the component and `revision` is its version ([ComponentProperties Attributes](https://docs.margo.org/specification/applications/application-description/#componentproperties-attributes)). With `wait: true`, the device waits for this component to start before moving on to the next one. `timeout` is the upper limit for that wait.

When publishing, `deploy/40-publish-samples.sh` replaces `${REGISTRY}` with the registry address (`192.168.150.1:5050`).

### Placement constraints

A profile also states the conditions a device must meet to run the application. These are the `placementConstraints` ([PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)). Hello World requires the device to "have an amd64 or arm64 CPU and at least 0.5 GiB of free memory", as follows.

```yaml
    placementConstraints:
      - matchExpressions:
          - key: margo.org/resource/cpu
            property: /cpus
            operator: ContainsAny
            itemSelector:
              matchExpressions:
                - property: /architecture
                  operator: In
                  values: ["amd64", "arm64"]
          - key: margo.org/resource/memory
            property: /available
            operator: GtEq
            values: [0.5]
```

Each expression consists of four parts: `key`, `property`, `operator`, and `values`. `key` is a key of the device capabilities (Profile), such as `margo.org/resource/cpu`, and `property` is a JSON Pointer into that value. So the second expression reads "`/available` of `margo.org/resource/memory` is at least 0.5 (`GtEq`)". The available keys are listed in each deployment technology specification ([Compose Profile Characteristics](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md), [Helm Profile Characteristics](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md)). Both define CPUs, memory, storage, peripherals, and interfaces.

There are rules for combining expressions. The elements of `placementConstraints` (rule sets) are combined with OR, and the `matchExpressions` within a rule set with AND. The example above has only one rule set, so both expressions must be satisfied.

There are ten operators: `In`, `NotIn`, `Exists`, `DoesNotExist`, `Gt`, `GtEq`, `Lt`, `LtEq`, `ContainsAll`, and `ContainsAny`. When the value is an array, as with the CPU, combine `ContainsAll` or `ContainsAny` with `itemSelector` to put conditions on the array's elements, as in the first expression. Values are case-sensitive.

Vision Inspector uses this mechanism to require that the device "has a peripheral in `margo.org/peripherals` whose `type` is `camera`". As a result, it is placed only on child devices that have a camera. For details of the rules, see [Match expression rules](https://docs.margo.org/specification/applications/application-description/#match-expression-rules) and [Object Array Item Matching](https://docs.margo.org/specification/applications/application-description/#object-array-item-matching) in the specification.

### Parameters and targets

Values passed to the application go in `parameters` ([Parameter Attributes](https://docs.margo.org/specification/applications/application-description/#parameter-attributes)). Hello World's host port is defined like this.

```yaml
parameters:
  hostPort:
    value: 8081
    targets:
      - pointer: HOST_PORT
        components: ["hello-web"]
```

`value` is the default value. `targets` says where in which component the value is passed ([Target Attributes](https://docs.margo.org/specification/applications/application-description/#target-attributes)). The meaning of `pointer` depends on the method. For Compose, it is the name of an environment variable referenced in `compose.yaml` (for example, `HOST_PORT`); for Helm, it is a path in the values (for example, `settings.plantId`).

Because `targets` is an array, one parameter can be passed to several components and methods. Line Monitor's `plantId` is an example. It passes the same value to the Compose component `monitor-web` as the environment variable `APP_PLANT_ID`, and to the Helm component `line-monitor` as `settings.plantId`.

```yaml
  plantId:
    targets:
      - pointer: APP_PLANT_ID
        components: ["monitor-web"]
      - pointer: settings.plantId
        components: ["line-monitor"]
```

Written this way, users fill in the same "Plant ID" field whichever method they choose.

### Form fields and input rules

The last part, `configuration`, defines the settings shown in the UI at deployment time and the rules for validating their values ([Configuration Attributes](https://docs.margo.org/specification/applications/application-description/#configuration-attributes), [Schema Attributes](https://docs.margo.org/specification/applications/application-description/#schema-attributes)). Let's look at Hello World's host port.

```yaml
    - name: Networking
      settings:
        - parameter: hostPort
          name: Host port
          description: Port published on the device.
          immutable: true
          schema: port
```

```yaml
    - name: port
      dataType: integer
      minValue: 1024
      maxValue: 65535
      allowEmpty: false
```

`sections` are the headings on the screen, and each entry in `settings` below them is one input field. `parameter` says which parameter the field is for, and `name` and `description` become the label and description shown on screen. `immutable: true` means the item cannot change after installation. Use it for values like ports that would cause trouble if changed later.

`schema` is the name of an input rule. The rules themselves are written together in `configuration.schema`. The `port` rule above means "an integer from 1024 to 65535; empty is not allowed". You can also specify string length (`maxLength`), regular expressions (`regexMatch`), choices (`options`), multiple selection (`multiselect`), decimal precision (`maxPrecision`), and more. Line Monitor's `margo.yaml` has an example of each.

### Vendor extensions

Following the specification's extension rules, you can add your own information in the form `x-<name>-extensions` ([Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions)). Line Monitor contains two kinds.

`x-margo-demo-wfm-extensions` is an extension for management servers and is written at the top level of the file. Only the management server reads it; it is not passed to devices. `x-margo-demo-device-extensions` is an extension for devices and is written in deployment profiles or components. It is included in the ApplicationDeployment and passed to the device.

```yaml
  - key: margo.org/deployment/compose
    id: line-monitor-compose
    description: Two Compose components installed in order (cache first, then the dashboard). Needs 1 GiB of memory and 2 GiB of storage.
    x-margo-demo-device-extensions:
      restartPolicy: always
```

Unknown extensions are ignored. So adding an extension never causes errors on management servers or devices that do not support it.

## Building a Compose component

A Compose component is written in `components/<component>/compose.yaml`. The device writes the parameters from the deployment instruction and the Margo variables to `.env` and runs `podman-compose up -d`.

The variables in `.env` are as follows.

- `MARGO_DEPLOYMENT_ID`: the deployment ID
- `MARGO_COMPONENT`: the component name
- `MARGO_APPLICATION_ID`: the application ID
- The parameter's `pointer`: the parameter value (for example, `HOST_PORT`)

Hello World's `compose.yaml` receives them as follows. `HOST_PORT` is the host port defined in `parameters` earlier.

```yaml
services:
  web:
    image: ${REGISTRY}/margo/images/demo-app:1.0.0
    restart: always
    ports:
      - "${HOST_PORT:-8081}:8080"
    environment:
      APP_TITLE: "Hello World (Margo)"
      APP_SUBTITLE: "Deployment ${MARGO_DEPLOYMENT_ID}"
      APP_GREETING: "${APP_GREETING:-Hello}"
      APP_ADDRESSEE: "${APP_ADDRESSEE:-World}"
      APP_COLOR: "${APP_COLOR:-#ee0000}"
      MARGO_DEPLOYMENT_ID: "${MARGO_DEPLOYMENT_ID}"
      MARGO_COMPONENT: "hello-web"
      MARGO_APPLICATION_ID: "com-margo-demo-hello-world"
```

When writing `compose.yaml`, follow three rules.

First, put supporting files such as `env_file` inside the component directory and reference them by relative path, so that they are packed into the Compose Archive together. Line Monitor's `monitor-web` uses `config/monitor.env` this way.

Second, point images at a registry the device can pull from (`${REGISTRY}/...`), because the device pulls the images itself.

Finally, do not hard-code the OTLP destination into the application. The device owner passes the destination through environment variables (such as `HTTP_OTEL_EXPORTER_OTLP_ENDPOINT`).

Components are published as Compose Archives (a single-layer tar.gz with a directory named after the component at the top level). `margo-gateway push-compose` builds exactly this format. Before extracting, the device verifies the digest and also checks that paths and links are safe ([Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure), [Security Constraints](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#security-constraints)).

A component with `wait: true` waits for startup before the next component begins ([Application Description Property Handling (Compose)](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling)). That is why Line Monitor lists the cache, `monitor-db`, first and the dashboard, `monitor-web`, after it.

## Building a Helm chart

Build Helm charts with Chart API v2. Parameters are received through the values (such as `settings.*`).

Some Helm features are not available on Margo devices. Do not use hooks, `lookup`, or CRDs ([Special Constraints (Helm)](https://github.com/margo/deployment-specification-helm/blob/pre-draft/README.md#special-constraints)). The OTLP variables are injected automatically into Pods in namespaces whose names start with `margo-`, so you do not need to write them in the chart.

In standalone mode, the device installs the chart as follows. When `wait` is `true`, it also adds `--wait --timeout <timeout>`.

```console
helm upgrade --install m-<first 8 characters of the deployment ID>-<component> oci://<repository> --version <revision> \
  -n margo-<first 8 characters of the deployment ID> --create-namespace -f values.json
```

For the requirements of devices that use Helm, see [Workload Target Requirements Supplemental Material (Helm)](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-workload-targets/workload-target-requirements.md) in the specification.

## Publishing

Once the components and the package are ready, publish them to the registry. `deploy/40-publish-samples.sh` publishes the samples, and you can publish your own packages with the same steps. The tool is `margo-gateway`, which is included in the Gateway image ([Command reference](../references/cli-commands.en.md#margo-gateway)).

The following diagram shows the exchange from publishing to catalog registration.

```mermaid
sequenceDiagram
  autonumber
  participant D as Developer (host)
  participant T as margo-gateway<br/>(tool container)
  participant R as Registry :5050
  participant W as Management server (northbound REST)
  D->>T: push-compose (component directory)
  T->>R: Push the Compose Archive (tag = revision)
  D->>R: helm push (chart tgz)
  D->>T: publish (package/ directory)
  T->>R: Push the Application Package (tag = metadata.version)
  D->>W: POST /wfm/v1/catalog (repository name)
  W->>R: Fetch the manifest and margo.yaml, and validate
  W-->>D: 201 (or 422 with the reason on failure)
```

A component's tag is its `revision`, and the package's tag is `metadata.version`. Making these two match what is written in `margo.yaml` is the most important point in publishing. The actual commands are as follows.

```bash
source deploy/env.sh
tool() { sudo podman run --rm --network "$PODMAN_NET" -v "$STATE_DIR/margo/data:/data:ro,z" \
  -v "$PWD/packages:/work:ro,z" localhost/margo/gateway:1.0.0 "$@"; }

# 1. Compose component (tag = revision)
tool push-compose -repo margo/components/hello-web -version 1.0.0 \
  -dir /work/hello-world/components/hello-web -name hello-web -description "Hello World web page"

# 2. Helm chart
helm package packages/line-monitor/charts/line-monitor -d /tmp/charts
helm push /tmp/charts/line-monitor-2.1.0.tgz oci://192.168.150.1:5050/margo/charts \
  --ca-file "$STATE_DIR/margo/margo-infra-ca.crt"

# 3. Application Package (tag = metadata.version)
tool publish -repo margo/apps/hello-world -dir /work/hello-world/package

# 4. Register in the management server's catalog
gw_api POST /catalog '{"repository":"margo/apps/hello-world"}'
```

> If you wrote `${REGISTRY}` in `margo.yaml`, replace it with the real address before publishing (`40-publish-samples.sh` copies the files to a temporary directory and replaces it there).

You can also publish from "Publish an Application Package" on "Application registry" in the UI (`POST /wfm/v1/registry/publish`).

## Checking the result

After publishing and registering, check that you wrote everything as intended.

If registration fails, the management server returns the reason. Common causes are wrong media types, a mismatch between tag and version, and mistakes in the description.

Even if registration succeeds, the description may still have issues. Open the application in the catalog and check whether any warnings appear under "Application description warnings".

You can check whether the placement constraints behave as intended in the deployment wizard. When you choose the target, the reason for each device's assessment is shown.

For the list of requirements in the specification, see [Margo specification requirements and their implementation](../references/spec-compliance.en.md#application-description--application-package--registry).
