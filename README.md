# Custom resources for ECK
[![ci](https://github.com/nosmicek/eck-custom-resources/actions/workflows/ci.yaml/badge.svg)](https://github.com/nosmicek/eck-custom-resources/actions/workflows/ci.yaml)
[![release](https://github.com/nosmicek/eck-custom-resources/actions/workflows/release.yaml/badge.svg)](https://github.com/nosmicek/eck-custom-resources/actions/workflows/release.yaml)

Kubernetes operator that manages resources in Elasticsearch and Kibana, such as index templates, roles or dashboards.

> This is a fork of [xco-sk/eck-custom-resources](https://github.com/xco-sk/eck-custom-resources), based on upstream
> [v0.8.0](https://github.com/xco-sk/eck-custom-resources/releases/tag/v0.8.0). It publishes its own chart and image with
> changes that are not released upstream yet, listed in the [release notes](https://github.com/nosmicek/eck-custom-resources/releases).
> The version numbers are independent of upstream.

## Requirements
- Elasticsearch and Kibana 9.x. The operator uses the Elasticsearch 9 client.
- Elasticsearch 9.2 or newer for the ES|QL view, dataset and data source.
- Helm 3.14 or newer for the upgrade command below.

## Installation

```shell
helm repo add eck-custom-resources-nosmo https://nosmicek.github.io/eck-custom-resources/
helm install eck-cr eck-custom-resources-nosmo/eck-custom-resources-operator
```

The configuration is described in the [chart README](charts/eck-custom-resources-operator/README.md).

## Usage
Describe the target cluster with an [Elasticsearch instance](docs/cr_elasticsearch_instance.md) or a
[Kibana instance](docs/cr_kibana_instance.md), and reference it from the other resources by `spec.targetInstance.name`.
Resources without `spec.targetInstance` use the cluster configured in the chart values `elasticsearch` and `kibana`.

The operator then creates, updates and deletes the resource in Elasticsearch or Kibana. See the
[samples](config/samples) and the documentation of the supported resources:

- For Elasticsearch:
  - [Elasticsearch Instance](docs/cr_elasticsearch_instance.md)
  - [Index](docs/cr_index.md)
  - [Index template](docs/cr_index_template.md)
  - [Index lifecycle policy](docs/cr_index_lifecycle_policy.md)
  - [Ingest pipeline](docs/cr_ingest_pipeline.md)
  - [Snapshot repository](docs/cr_snapshot_repo.md)
  - [Snapshot lifecycle policy](docs/cr_snapshot_lifecycle_policy.md)
  - [User](docs/cr_user.md)
  - [Role](docs/cr_role.md)
  - [API key](docs/cr_apikey.md)
  - [Component template](docs/cr_component_template.md)
  - [Inference endpoint](docs/cr_inference_endpoint.md)
  - [Synonyms set](docs/cr_synonyms_set.md)
  - [Query ruleset](docs/cr_query_ruleset.md)
  - [Search application](docs/cr_search_application.md)
  - [ES|QL view](docs/cr_esql_view.md)
  - [ES|QL dataset](docs/cr_esql_dataset.md)
  - [ES|QL data source](docs/cr_esql_data_source.md)
- For Kibana:
  - [Kibana Instance](docs/cr_kibana_instance.md)
  - [Space](docs/cr_space.md)
  - [Index pattern](docs/cr_index_pattern.md)
  - [Saved search](docs/cr_saved_search.md)
  - [Visualization](docs/cr_visualization.md)
  - [Lens](docs/cr_lens.md)
  - [Dashboard](docs/cr_dashboard.md)
  - [Data View](docs/cr_data_view.md)

## Resource deletion

Every managed resource carries a finalizer, so deleting the Kubernetes object also
deletes its counterpart in Elasticsearch or Kibana. If that call fails the object
stays in `Terminating` and is retried, rather than disappearing and leaving the
remote object behind.

Because a blocked finalizer also blocks deletion of the namespace holding it, the
operator releases the finalizer without attempting remote deletion when the call
could never succeed:

- the target `ElasticsearchInstance` / `KibanaInstance` no longer exists
- the referenced authentication or certificate secret no longer exists
- the target instance has `enabled: false`

A resource that is already absent from Elasticsearch or Kibana (HTTP 404) counts as
deleted, so re-deleting never wedges.

To keep a resource in Elasticsearch or Kibana while removing the Kubernetes object,
annotate it:

```yaml
metadata:
  annotations:
    eck.github.com/skip-remote-delete: "true"
```

Anything else - a cluster that is unreachable, credentials without delete
permission, a resource still referenced by another - keeps the object in
`Terminating` until it is resolved. To force it through, remove the finalizer:

```shell
kubectl patch <kind> <name> --type=merge -p '{"metadata":{"finalizers":[]}}'
```

## Upgrade

```shell
helm repo update
helm upgrade eck-cr eck-custom-resources-nosmo/eck-custom-resources-operator --reset-then-reuse-values --atomic
```

Do not use `--reuse-values`, it leaves out values that are new in the chart.

Before the operator is upgraded, a job applies the CRDs packaged in the chart, because Helm itself never updates them. If
the job fails, the upgrade stops and the previous operator keeps running. To see the reason, run
`kubectl logs job/eck-cr-eck-custom-resources-operator-crds`.

The job needs:

- an account running Helm that is allowed to create ClusterRoles and ClusterRoleBindings and to grant access to CRDs
- access to the `registry.k8s.io/kubectl` image, or to a mirror set in `crdUpgradeJob.image.repository`

The CRDs are applied with `--force-conflicts`, so manual changes to them are overwritten.

`helm rollback eck-cr` returns the previous operator. The CRDs and the custom resources stay as they are.

### Upgrade without the job
With `crdUpgradeJob.enabled=false`, or when the chart is not deployed with `helm upgrade`, apply the CRDs before each
upgrade from a checkout of the released tag:

```shell
kubectl apply --server-side --force-conflicts -f config/crd/bases/
```

The operator needs all of its CRDs, including those you do not use. If any is missing, it starts and reports ready, but
exits after about two minutes.

### Changes in 1.0
- An object whose remote deletion fails stays in `Terminating` until the deletion succeeds, see
  [Resource deletion](#resource-deletion).
- An [API key](docs/cr_apikey.md) is created only once. Changes of `spec.body` no longer create another key, and keys
  created by earlier updates are not removed from Elasticsearch.

## Uninstallation

```shell
helm uninstall eck-cr
```

The CRDs and the custom resources stay in Kubernetes, and their counterparts stay in Elasticsearch and Kibana.

## Help and troubleshooting
Report problems of this fork in [its issues](https://github.com/nosmicek/eck-custom-resources/issues), others
[upstream](https://github.com/xco-sk/eck-custom-resources/issues).

## License
Licensed under the Apache License, Version 2.0; see [LICENSE.md](LICENSE.md)
