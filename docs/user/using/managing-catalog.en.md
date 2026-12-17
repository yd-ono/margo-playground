[日本語](managing-catalog.md) | **English**

# Managing the application catalog

The applications that go onto factory devices are built by many different vendors. If every vendor distributed them differently, operators would have to learn a new procedure each time. Margo avoids this by standardizing where applications are published and how they are imported. Application developers publish packages to an application registry, and the management server (Workload Fleet Manager, the side that distributes applications) reads them from there and adds them to its catalog ([Application Registry](https://docs.margo.org/specification/applications/application-registry/)).

This document is for people who manage the management server's catalog. By the end, you will be able to inspect the registry, publish a package and register it in the catalog, and read an application's details.

## The overall flow

An application goes through four stages before it is in the catalog and deployed. The following diagram shows the flow.

```mermaid
flowchart LR
  devr["Application developer"] -- "1. Publish (push)" --> reg[("Application registry<br/>OCI registry")]
  reg -- "2. Register with the management server<br/>(read and validate)" --> wfm["Management server catalog"]
  wfm -- "3. Check the details" --> ui["Application catalog screen"]
  ui -- "4. Deploy" --> dep["Deployment"]
```

1. Publish. The application developer pushes the package to the registry. In the UI, use "Publish an Application Package" on "Application registry" ([Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)).
2. Register it in the catalog. The management server reads the package from the registry and validates it. In the UI, use "Register" on "Application registry" ([Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)).
3. Check the details. Open the application in "Application catalog" and look at the contents of its Application Description ([Application Description](https://docs.margo.org/specification/applications/application-description/)).
4. Deploy. Start from the application details ([Deploying applications](deploying-applications.en.md)).

What matters is that publishing and registering are separate stages. The registry is the warehouse where applications are kept, while the catalog is the list of items the management server has taken in as "approved for use at this site".

## Inspecting the registry

The "Application registry" screen lists the repositories in the OCI registry (`192.168.150.1:5050`) together with their kind.

There are four kinds: Margo application packages (for example, `margo/apps/hello-world`), Compose Archive components (for example, `margo/components/hello-web`), Helm charts (for example, `margo/charts/line-monitor`), and container images (for example, `margo/images/demo-app`). Of these, only Margo application packages can be registered in the catalog. The other three are components referenced by packages.

Right after installation, three sample applications are already registered in the catalog: Hello World (1.0.0 / 1.1.0), Line Monitor (2.1.0 / 2.2.0), and Vision Inspector (1.0.0). Line Monitor's vendor is Kaizen Analytics and Vision Inspector's vendor is OptiSense Vision, both fictional companies. The vendor name is taken from `metadata.catalog.organization` in `margo.yaml` ([Organization Attributes](https://docs.margo.org/specification/applications/application-description/#organization-attributes)).

## Publishing a package

To publish a package from the UI, follow these steps. First open the "Application registry" screen. The numbers in the screen below are referred to in the steps of this section and the next.

![The Application registry screen, with the register box, the publish box and the repository list numbered](../../images/screens/en/registry.png)

1. Use the "Publish an Application Package" box (②).
2. Enter the "Repository", then choose `margo.yaml` and the "Resources" (icon, description, release notes, license).
3. Click "Push to registry". This runs the application developer's push procedure (push the blobs, then push the manifest).
4. Once it is published, "Register" it with the management server as described in the next section.

To publish from the command line, see [Building application packages](../building/building-application-packages.en.md).

## Registering in the catalog

Next, import the published package into the catalog.

1. In the list on the "Application registry" screen (③ in the screen of the previous section), click "Register" for an unregistered package. A registered package shows "Open in catalog" instead. Alternatively, enter the repository name and click "Register" in the "Register a repository" box (①).
2. The management server reads the registry following the procedure in the specification.
3. The management server validates the contents. If they do not conform, the UI shows "The management server rejected the package" and the package is not registered.

With the API, use `POST /wfm/v1/catalog` (body `{"repository": "margo/apps/hello-world"}`). To unregister, use `DELETE /wfm/v1/catalog/{repo}`. You can also move to the "Application registry" screen from "Add from registry" on the "Application catalog" screen.

### What happens behind the scenes

When you click "Register", the management server reads the package through the standard OCI registry API. The following diagram shows the order.

```mermaid
sequenceDiagram
  autonumber
  participant W as Management server
  participant R as Application registry (OCI)
  W->>R: GET /v2/{name}/tags/list (paged with n and last)
  R-->>W: List of tags (versions)
  W->>R: GET /v2/{name}/manifests/{tag}
  R-->>W: OCI manifest (list of layers)
  W->>R: GET /v2/{name}/blobs/{digest}
  R-->>W: Application Description, icon, description, and so on
  W->>W: Validate the contents and add to the catalog
```

The management server first learns the versions from the tag list, then reads the manifest for each version. The manifest lists the files (layers) contained in the package. Finally, it fetches those files one by one.

In other words, Margo packages are stored in the same OCI format as container images. That is why you can use an ordinary OCI registry as the application registry without setting up any special server.

### What the management server checks

Before adding a fetched package to the catalog, the management server checks that it follows the rules of the specification ([Application Package Manifest](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest), [Margo-Specific Media Types](https://docs.margo.org/specification/applications/application-registry/#margo-specific-media-types)). It checks the following points.

- Package type: `artifactType` is `application/vnd.margo.app.v1+json` and the config is empty
- Application description: there is an Application Description layer (`application/vnd.margo.app.description.v1+yaml`)
- Resources: the media types of the icon, description, release notes, and license are correct
- Version: the tag matches `metadata.version` ([List Margo Application Package Versions](https://docs.margo.org/specification/applications/application-registry/#list-margo-application-package-versions))
- Contents of the application description: the id, patterns, how placement constraints are written, parameter targets, and so on follow the structure and rules of the specification

If any of these fails, registration is rejected and the reason is shown.

## Checking an application's details

The "Application catalog" screen shows the registered applications as cards.

![The Application catalog, with Add from registry, the filters and an application card numbered](../../images/screens/en/catalog.png)

- ① "Add from registry" opens the "Application registry" screen.
- ② Filter the cards by deployment technology or tag. You can also type a name in the search box.
- ③ Click a card to open the application's details. The card's "Deploy" starts deploying the latest version.

When you open an application, the contents of the package are shown across several tabs.

![The Line Monitor details, with the version choice, the deploy button, the tabs and the details box numbered](../../images/screens/en/catalog-detail.png)

- ① Choose the version to deploy.
- ② "Deploy this version" starts deploying the chosen version ([Deploying applications](deploying-applications.en.md)).
- ③ The tabs switch what is shown. Each tab is explained below.
- ④ "Details" shows the application ID, the version, the providing organization, when it was imported, and the vendor extensions.

Let's go through the tabs from left to right.

The "Overview" tab shows the Markdown description, the providing organization, the author, the website, the tags, and the list of this application's deployments. These come from the catalog information in the application description ([Catalog Attributes](https://docs.margo.org/specification/applications/application-description/#catalog-attributes)).

The "Deployment profiles" tab lists the Compose and Helm profiles. For each profile, you can see the components (in installation order) and the conditions a device must meet to run it (placement constraints) ([DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes), [PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)).

The "Parameter" tab shows each parameter's default value, where it is passed (location and component), and its form field and input rules ([Defining configurable application parameters](https://docs.margo.org/specification/applications/application-description/#defining-configurable-application-parameters)). The form you fill in when deploying is built from what is written here.

The "Application Description" tab lets you switch between the raw YAML of `margo.yaml` and an explanation of each field, so you can compare them.

![The Application Description tab, with the view switch and the structure guide numbered](../../images/screens/en/catalog-description.png)

- ① Switch between "Structure guide" and "margo.yaml".
- ② The structure guide shows the meaning of each main field and a summary of its contents.

The "Release notes" and "License" tabs show the contents of those resource files.

The "OCI package" tab shows the form in which the package is stored in the registry. You can check the table of contents (image manifest) and the type of each file (media type) ([Application Package Manifest](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest)).

If anything in the application description looks questionable, a warning appears under "Application description warnings".

### How vendor extensions are handled

The specification defines extension rules so that vendors can add their own information ([Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions)). Line Monitor contains two kinds of vendor extension as examples.

`x-margo-demo-wfm-extensions` is an extension aimed at management servers. This management server does not support it, so it neither uses it nor passes it to devices. The UI shows it as "Management server extensions".

`x-margo-demo-device-extensions` is an extension aimed at devices. It is included in the ApplicationDeployment and passed to the device. The UI shows it as "Device-targeted extensions (propagated)".

Unknown extensions are skipped rather than treated as errors. This means packages written for other management servers can also be imported into this catalog.

## Related documents

- [Deploying applications](deploying-applications.en.md)
- [Building application packages](../building/building-application-packages.en.md)
