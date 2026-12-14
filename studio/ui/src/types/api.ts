export interface Metadata {
  id: string;
  version?: string;
  kindVersion?: string;
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
}

export interface Reference {
  kind: string;
  id: string;
  version?: string;
}

export type Scope = Record<string, string>;

export interface ReferenceRule {
  path: string;
  target_kind?: string;
  target_kinds?: string[];
  required?: boolean;
}

export type OverrideOperation =
  | "replace-scalar"
  | "replace-value"
  | "map-entry-add-or-replace"
  | "map-entry-replace"
  | "array-entry-upsert"
  | "array-entry-replace";

export interface OverrideRule {
  path: string;
  operation: OverrideOperation;
  additionalProperties?: boolean;
  allowObjectValues?: boolean;
  allowRemove?: boolean;
  keyField?: string;
  min?: number;
  max?: number;
}

export interface ConstraintRule {
  type: "member-of" | "ref-member-of" | "sum-equals" | "unique-by" | "json-string";
  path: string;
  ref_path?: string;
  target_path?: string;
  target?: number | string;
}

export interface JSONSchema {
  type?: string;
  const?: unknown;
  enum?: unknown[];
  minimum?: number;
  maximum?: number;
  minItems?: number;
  properties?: Record<string, JSONSchema>;
  required?: string[];
  items?: JSONSchema;
  additionalProperties?: boolean | JSONSchema;
  [key: string]: unknown;
}

export interface KindSpec {
  versioning?: "strict" | "unversioned";
  schema: JSONSchema;
  references: ReferenceRule[];
  overrides: OverrideRule[];
  constraints?: ConstraintRule[];
}

export interface Kind {
  apiVersion: string;
  kind: "Kind";
  metadata: Metadata;
  spec: KindSpec;
}

export interface Definition {
  apiVersion: string;
  kind: string;
  metadata: Metadata;
  spec: Record<string, unknown>;
}

export interface OverlaySpec {
  target: Reference;
  scope: Scope;
  changes: Record<string, unknown>;
}

export interface Overlay {
  apiVersion: string;
  kind: "Overlay";
  metadata: Metadata;
  spec: OverlaySpec;
}

export interface MigrationStep {
  op: "rename-field" | "set-default" | "remove-field" | "map-value";
  from?: string;
  to?: string;
  path?: string;
  value?: unknown;
  mapping?: Record<string, unknown>;
}

export interface Migration {
  apiVersion: string;
  kind: "Migration";
  metadata: Metadata;
  spec: {
    targetKind: string;
    fromKindVersion: string;
    toKindVersion: string;
    steps: MigrationStep[];
  };
}

export interface EngineError {
  code: string;
  artifact?: string;
  path?: string;
  message: string;
}

export interface Provenance {
  source: "base" | "overlay";
  definition?: string;
  overlay?: string;
  scope?: Scope;
}

export interface ResolvedDefinition {
  definition: Definition;
  kindVersion: string;
  provenance: Record<string, Provenance>;
}

export interface ResolvedGraph {
  root: Reference;
  definitions: Record<string, ResolvedDefinition>;
  dependencies?: Reference[];
}

export interface FieldDiff {
  path: string;
  op: "added" | "removed" | "modified";
  before?: unknown;
  after?: unknown;
  beforeSource?: Provenance;
  afterSource?: Provenance;
}

export interface NodeDiff {
  key: string;
  op: "added" | "removed" | "modified";
  beforeKindVersion?: string;
  afterKindVersion?: string;
  fieldChanges?: FieldDiff[];
}

export interface GraphDiff {
  beforeRoot: Reference;
  afterRoot: Reference;
  changed: boolean;
  nodes: NodeDiff[];
}

export interface DefinitionItem {
  ref: string;
  kind: string;
  id: string;
  version: string;
  kindVersion: string;
  contentHash: string;
  definition: Definition;
}

export interface OverlayItem {
  key: string;
  target: Reference;
  scope: Scope;
  overlay: Overlay;
}

export interface MigrationItem {
  artifact: string;
  targetKind: string;
  fromKindVersion: string;
  toKindVersion: string;
  migration: Migration;
}

export interface WorkspaceResponse {
  packDir?: string;
  writable: boolean;
  kinds: Kind[];
  definitions: DefinitionItem[];
  overlays: OverlayItem[];
  migrations: MigrationItem[];
}

export interface GraphResponse {
  root: string;
  dependencies: string[];
  edges: Record<string, string[]>;
  kindVersions: Record<string, string>;
}

export interface ResolveResponse {
  resolved: ResolvedGraph;
  diff: GraphDiff;
}

export interface MaterializedGraph {
  root: Reference;
  spec: Record<string, unknown>;
  provenance: Record<string, Provenance>;
}

export interface DependentEdge {
  dependent: Reference;
  target: Reference;
  path: string;
}

export interface ImpactReport {
  target: Reference;
  direct?: DependentEdge[];
  transitive?: Reference[];
}

export interface Snapshot {
  definition: Definition;
  kindVersion: string;
  contentHash: string;
}

export interface Bundle {
  apiVersion: string;
  kind: "Bundle";
  root: Reference;
  snapshots: Record<string, Snapshot>;
  dependencies?: Reference[];
  contentHash: string;
}

export interface DefinitionAuthorResponse {
  valid: boolean;
  ref: string;
  contentHash: string;
  definition: Definition;
  persisted: boolean;
  writtenFile?: string;
}

export interface OverlayAuthorResponse {
  valid: boolean;
  key: string;
  overlay: Overlay;
  effectiveSpec: Record<string, unknown>;
  provenance: Record<string, Provenance>;
  fieldChanges: FieldDiff[];
  persisted: boolean;
  writtenFile?: string;
}

export interface OverlayMigrationResult {
  sourceOverlay: string;
  compatible: boolean;
  migratedOverlay?: Overlay;
  fieldChanges?: FieldDiff[];
  error?: EngineError;
}

export interface DependentImpact {
  definition: Reference;
  kindVersion: string;
  path: string;
  currentRef: Reference;
  newRef: Reference;
}

export interface MigrationRunResponse {
  migration: string;
  targetKind: string;
  fromKindVersion: string;
  toKindVersion: string;
  sourceRef: Reference;
  targetRef: Reference;
  compatible: boolean;
  contentHash: string;
  definition: Definition;
  fieldChanges: FieldDiff[];
  overlays: OverlayMigrationResult[];
  dependents: DependentImpact[];
  applied: boolean;
  writtenFiles?: string[];
}

export interface ConditionTrace {
  field: string;
  op: string;
  missing?: boolean;
  actual?: unknown;
  expected?: unknown;
  paramPath?: string;
  paramSource?: Provenance;
  passed: boolean;
}

export interface RuleTrace {
  ruleId: string;
  priority?: number;
  matched: boolean;
  conditions: ConditionTrace[];
}

export interface DecisionEvaluateResponse {
  decisionRef: Reference;
  hitPolicy: string;
  matched: boolean;
  usedDefault?: boolean;
  matchedRuleIds: string[];
  output?: Record<string, unknown>;
  outputs?: Array<Record<string, unknown>>;
  parameterProvenance?: Record<string, Provenance>;
  trace: RuleTrace[];
}

export interface TransformStepTrace {
  stepId: string;
  op: string;
  target?: string;
  applied: boolean;
  skipped?: boolean;
  itemsIn?: number;
  itemsOut?: number;
  paramPaths?: string[];
}

export interface TransformExecuteResponse {
  pipelineRef: Reference;
  mode: string;
  output: Record<string, unknown>;
  parameterProvenance?: Record<string, Provenance>;
  trace: TransformStepTrace[];
}

export interface TemplateRenderResponse {
  templateRef: Reference;
  format: string;
  rendered?: string;
  parts?: Record<string, string>;
  slotProvenance?: Record<string, Provenance>;
  parameterProvenance?: Record<string, Provenance>;
}

export interface WorkflowStepResult {
  id: string;
  type: "decision" | "transform" | "template" | "action" | "set" | string;
  status: "completed" | "skipped" | "dry_run" | string;
  skipReason?: string;
  targetRef?: Reference;
  action?: string;
  output?: unknown;
  slotProvenance?: Record<string, Provenance>;
  parameterProvenance?: Record<string, Provenance>;
}

export interface WorkflowRunResponse {
  workflowRef: Reference;
  executionOrder: string[];
  steps: Record<string, WorkflowStepResult>;
  output?: Record<string, unknown>;
  dryRun: boolean;
  parameterProvenance?: Record<string, Provenance>;
}

export interface ResolvedUISection {
  id: string;
  title?: string;
  description?: string;
  order: number;
  collapsible?: boolean;
  collapsed?: boolean;
  visible: boolean;
}

export interface ResolvedUIOption {
  value: unknown;
  label: string;
  disabled?: boolean;
}

export interface ResolvedUIField {
  id: string;
  name: string;
  type: string;
  section?: string;
  order: number;
  width: "full" | "half" | "third" | "quarter" | string;
  label?: string;
  placeholder?: string;
  helpText?: string;
  visible: boolean;
  disabled: boolean;
  readOnly: boolean;
  required: boolean;
  value?: unknown;
  options?: ResolvedUIOption[];
  min?: number | string;
  max?: number | string;
  minLength?: number;
  maxLength?: number;
  pattern?: string;
  errors?: string[];
  warnings?: string[];
}

export interface ResolvedUIAction {
  id: string;
  kind: "submit" | "button" | "reset" | "link" | string;
  label?: string;
  variant: "primary" | "secondary" | "danger" | "ghost" | string;
  order: number;
  visible: boolean;
  disabled: boolean;
  href?: string;
}

export interface UIValidationIssue {
  fieldId: string;
  ruleId?: string;
  message: string;
  severity: "error" | "warning" | string;
}

export interface UIEvaluateResponse {
  uiRef: Reference;
  title: string;
  description?: string;
  layout: string;
  valid: boolean;
  values: Record<string, unknown>;
  sections?: ResolvedUISection[];
  fields: ResolvedUIField[];
  actions?: ResolvedUIAction[];
  errors?: UIValidationIssue[];
  warnings?: UIValidationIssue[];
  fieldProvenance?: Record<string, Provenance>;
  parameterProvenance?: Record<string, Provenance>;
}
