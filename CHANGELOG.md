# Changelog

All notable changes to Orphyl are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to `v0.x` semantic versioning while in Public Preview / Beta prior to the `v1.0.0` API lock.

## [0.6.1] - 2026-12-14

- Added `OpReplaceValue` (`replace-value`) overlay operation for declared scalar/array/object field replacement, `KindRegistry.RegisterGraphValidator` cross-node Go validation hooks, and generic typed Go helpers (`DecodeSnapshotSpec`, `DecodeSpec`, `MaterializeInto`).
- Added `orphyl version` (with build `-ldflags` injection in `Makefile` and `.github/workflows/release.yml`), `orphyl materialize`, `orphyl impact`, and `orphyl bundle freeze` / `verify` CLI commands.
- Wired unversioned Definition authoring/persistence, `POST /api/v1/materialize`, `GET /api/v1/impact`, and `POST /api/v1/bundle` into Orphyl Studio API and Web UI.

## [0.6.0] - 2026-12-14

- Added opt-in per-Kind versioning (`Kind.Spec.Versioning`: `"strict"` default vs. `"unversioned"`) allowing leaf Definitions to omit `metadata.version` and update atomically in place without cascading version bumps across parent models.
- Added `engine.ParseAnyReference`, `Reference.ValidateAny`, unversioned target support in `BuildGraph`, `Resolver`, overlays, and `PinDefinitionReferences`, duplicate unversioned definition detection in `pack.LoadDir`, and `ParseAnyReference` support in `cmd/orphyl`.
- Added content-addressed immutable release bundles (`engine.FreezeBundle`, `engine.VerifyBundle`, `Bundle.Reader`) to capture unversioned dependencies cleanly at release boundaries.
- Added polymorphic reference rules (`ReferenceRule.TargetKinds` and `"*"` wildcard), optional `Metadata.Labels` / `Metadata.Annotations`, recursive graph expansion (`engine.Materialize` with remapped RFC 6901 provenance), and reverse impact analysis (`engine.FindDependents`, `DefinitionStore.FindDependents`).

## [0.5.2] - 2026-12-13

- Repositioned living documentation (`README.md`, `docs/status.md`, `docs/core-architecture.md`, `docs/spec-v0.md`) from prototype framing to `v0.5` Public Preview / Beta.
- Added `CHANGELOG.md` covering releases from `v0.1.0` onward.
- Added CLI unit and end-to-end test suite in `cmd/orphyl/main_test.go`.
- Added Go fuzz tests for untrusted-input parsers in `expr/fuzz_test.go`, `template/fuzz_test.go`, and `engine/fuzz_test.go`.

## [0.5.1] - 2026-12-13

- Refreshed Orphyl Studio UI with brand styling, theme tokens, self-hosted Montserrat fonts, and favicons.
- Added dark/light README header logos in `docs/assets/` and separated the full brand kit outside the open-source repository.

## [0.5.0] - 2026-12-10

- Added configurable, deterministic multi-tenant execution guardrails (`DefaultLimits()`, `Limits`, `SetLimits`, `WithLimits`, `ParseWithLimits`, `EvalWithLimits`, and `*_LIMIT_EXCEEDED` error codes) across all six Layer 2 engines (`expr/`, `decision/`, `transform/`, `template/`, `workflow/`, `ui/`).
- Documented the two-repository Open-Core boundary (`orphyl` Apache 2.0 vs. closed-source Layer 3 SaaS Control Plane) in `docs/open-core-architecture.md` and updated `docs/embedding-and-cli.md`.

## [0.4.0] - 2026-12-10

- Added the Dynamic UI engine (`ui/`), capability pack (`packs/ui/`), `orphyl ui` CLI subcommand, and Studio `POST /api/v1/ui/evaluate` endpoint with the interactive Dynamic UI Playground.

## [0.3.0] - 2026-12-09

- Added the Template engine (`template/`), capability pack (`packs/templates/`), `orphyl render` CLI subcommand, and Studio `POST /api/v1/templates/render` endpoint.
- Added the Workflow engine (`workflow/`), capability pack (`packs/workflows/`), `orphyl run` (including `--dry-run`) CLI subcommand, and Studio `POST /api/v1/workflows/run` endpoint.
- Added interactive Studio Web UI Playgrounds for Decisions, Transforms, Templates, and Workflows, plus Studio and workflow clone hygiene fixes.

## [0.2.0] - 2026-12-08

- Added the Data Transformation engine (`transform/`), capability pack (`packs/transforms/`), `orphyl transform` CLI subcommand, and Studio `POST /api/v1/transforms/execute` endpoint.

## [0.1.0] - 2026-12-08

- Initial tagged release of Orphyl Core (`engine/`, `pack/`, `cmd/orphyl/`), semantic constraints (`sum-equals`, `unique-by`, `member-of`, `ref-member-of`, `json-string`), multi-target and ordered per-target overlays with explicit removal (`{"$op": "remove"}`) and keyed-array operations, deterministic `diff`, `migrate/` (`orphyl migrate`), `expr/` expression engine, `decision/` engine with pre-compiled hot paths (`CompiledTable`), embedded Orphyl Studio UI (`studio/`), `SnapshotReader` and host version-binding helpers, Apache 2.0 `LICENSE`, `Makefile`, and GitHub Actions CI.
