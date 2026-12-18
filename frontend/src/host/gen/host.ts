
export type AIApplicationTotal = {
  resource?: AssetRef;
  application: AssetBinding;
  calls: number;
  sharedCalls: number;
  input: number;
  output: number;
  cost: number;
  costUnknown: number;
};

export type AICaller = {
  kind: string;
  name?: string;
  version?: string;
  tool?: string;
  model?: string;
  event?: string;
  run?: string;
  channel?: string;
  threadRoot?: string;
  input?: number;
  output?: number;
  cached?: number;
  cost?: number;
  due?: string;
  approvedBy?: string;
  hops?: number;
};

export type AICostThresholds = {
  soft?: number;
  hard?: number;
};

export type AIFunction = {
  proposal?: ProposalPolicy;
  conversation?: boolean;
  name: string;
  title: string;
  description: string;
  object: string;
  fields: string[];
  instructions: string;
  output: Field[];
  outputMode?: string;
  model?: string;
  modelOptions?: ModelOptions;
  maxInputBytes: number;
  maxOutputBytes: number;
  maxTokens: number;
  roles: string[];
};

export type AIModelBinding = {
  stage?: string;
  policyRevision?: string;
  providerOrigin?: string;
  inferenceLocation?: string;
  purpose?: string;
  model: string;
  options: ModelOptions;
  revision?: number;
  capabilities?: ModelCapabilities;
  provider?: Provider;
};

export type AIQuota = {
  reservedTokens: number;
  unsettledCalls: number;
  dailyTokens: number;
  usedTokens: number;
  perMinute: number;
  usedCalls: number;
};

export type AIReservation = {
  requestHash?: string;
  call: string;
  at: string;
  member: string;
  agent?: boolean;
  model: string;
  run?: string;
  input: number;
  output: number;
  accounted?: number;
  state: string;
};

export type AIRoutingMatrix = {
  slots: AIRoutingSlot[];
  fallback?: string;
  ready: boolean;
};

export type AIRoutingSlot = {
  slot: string;
  layer: string;
  setting: string;
  title: string;
  description: string;
  configured: string;
  effective: string;
  inherited?: boolean;
  policy?: string;
  providerOnline: boolean;
  compatible: string[];
};

export type AITrainingCandidate = {
  authorization?: string;
  actionDefinition?: string;
  modelConfig?: string;
  target?: string;
  expectedSources?: Record<string, number>;
  id: string;
  tenant: string;
  intent: string;
  run: string;
  step: number;
  app: string;
  action: string;
  definition: string;
  sources: Record<string, number>;
  sourceFields?: Record<string, string[]>;
  model?: string;
  policyRevision?: string;
  evidence: string;
  at: string;
  policy?: string;
  policyVersion?: number;
  outcome: string;
  chosen?: Record<string, unknown>;
  rejected?: Record<string, unknown>;
  critique?: string;
  qualityEvidence?: string;
  approved: boolean;
  revoked: boolean;
  problems?: string[];
};

export type AITrainingExport = {
  id: string;
  format: string;
  jsonl: string;
  manifest: unknown;
};

export type AITrainingPolicy = {
  id: string;
  revision: number;
  enabled: boolean;
  effectiveAt: string;
  fields: string[];
  trainingAllowed: boolean;
  providerAllowed: boolean;
  qualityRule?: string;
  retainDays: number;
};

export type AITrainingReport = {
  policies: AITrainingPolicy[];
  candidates: AITrainingCandidate[];
};

export type AIUsage = {
  reservations?: AIReservation[];
  applications?: AIApplicationTotal[];
  calls: Usage[];
  totals: Total[];
};

export type AccessConfig = {
  roles: CustomRole[];
  policies: PolicyRecord[];
  teams: Team[];
  markings?: Marking[];
};

export type AccessRequest = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  requester: string;
  scope: string;
  project?: string;
  app?: string;
  role?: string;
  unit?: string;
  structure?: string;
  reason: string;
  until?: string;
  state: string;
  approvers: string[];
  decidedBy?: string;
  decidedAt?: string;
  outcome?: string;
  granted?: string;
  canDecide?: boolean;
};

export type Account = {
  member: string;
  displayName?: string;
  givenName?: string;
  familyName?: string;
  title?: string;
  pronouns?: string;
  email?: string;
  phone?: string;
  avatar?: string;
  language?: string;
  timezone?: string;
  dateFormat?: string;
  numberFormat?: string;
  weekStart?: string;
  inApp?: boolean;
  mail?: boolean;
  digest?: string;
  quietFrom?: string;
  quietTo?: string;
  statusText?: string;
  statusTone?: string;
  statusUntil?: string;
  homePage?: string;
  theme?: string;
  styleTheme?: string;
  accentTone?: string;
  density?: string;
  railExpanded?: boolean;
  sidebarCollapsed?: boolean;
  sidebarWidth?: number;
  lastSeen?: string;
  effective: {
    language: string;
    timezone: string;
    dateFormat: string;
    numberFormat: string;
    weekStart: string;
    email: string;
    digest: string;
    avatar: string;
  };
  subjects: string[];
};

export type Action = {
  reverse?: string;
  adoption?: ProposalAdoption;
  schemaVersion?: SchemaVersion;
  schema: string;
  target: string;
  capability: string;
  title: string;
  description: string;
  payload: Field[];
  uses?: string[];
  optionalUses?: string[];
  unconnected?: string[];
  needsApproval?: boolean;
  ask?: boolean;
  askReason?: string;
  new?: boolean;
  idPrefix?: string;
  automation?: boolean;
  confirmationOnly?: boolean;
  open?: string;
};

export type ActionCheckRequest = {
  target: PageModelRecord;
  inputs?: unknown;
};

export type ActionCheckResult = {
  impact?: ObjectPublishImpact;
  allowed: boolean;
  message?: string;
  conditions: ActionConditionCheck[];
  issues?: FieldIssue[];
  authorization?: Verdict;
};

export type ActionConditionCheck = {
  allowed: boolean;
  needsInputs?: boolean;
  message: string;
};

export type ActiveConversationItem = {
  sessionId: string;
  channelKind: string;
  channelId?: string;
  counterparty?: string;
  controller: string;
  pendingConfirmCount?: number;
  handoffBrief?: string;
  lastUtterance?: string;
  refs?: string[];
  startedAt: string;
  updatedAt: string;
};

export type AgentReleaseDescriptor = {
  name: string;
  title: string;
  description: string;
  model?: string;
  modelOptions?: ModelOptions;
  instructions: string;
  tools: string[];
  toolBindings?: Record<string, AssetRef>;
  budget: Budget;
  checkpoints?: string[];
  handoffRole?: string;
  cases?: unknown;
  native?: boolean;
  guard?: boolean;
  handoff?: boolean;
};

export type AgentRunRecord = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  scopes?: string[];
  reviewers?: string[];
  toolOnly?: boolean;
  handoff?: string;
  applications?: AssetBinding[];
  release?: string;
  definitionVersion?: string;
  agent: string;
  title: string;
  goal: string;
  ref?: string;
  seen?: string;
  onBehalf?: string;
  acts?: boolean;
  language?: string;
  flow?: string;
  token?: number;
  step?: string;
  state: "running" | "waiting" | "done" | "stopped";
  model?: string;
  modelBinding?: AIModelBinding;
  protocol?: Record<string, unknown>;
  steps: RunStep[];
  pending?: ToolCall[];
  stepsUsed: number;
  tokensUsed: number;
  actionsUsed: number;
  cost?: number;
  result?: string;
  task?: string;
  stopped?: string;
  proposals?: Draft[];
  draft?: Draft[];
  citations?: Citation[];
  signals?: Signal[];
  withheld?: boolean;
};

export type Aggregate = {
  source: string;
  field?: string[];
};

export type AggregateWindowEdge = {
  id: string;
  revision: number;
  time: string;
};

export type AggregateWindowQuery = {
  timeField: string;
  field: string;
  rows: number;
  threshold: string;
};

export type AggregateWindowResult = {
  timeField: string;
  field: string;
  requestedRows: number;
  threshold: string;
  generation: string;
  total: number;
  timed: number;
  missingTime: number;
  count: number;
  valid: number;
  missing: number;
  above: number;
  min?: number;
  mean?: number;
  max?: number;
  first?: AggregateWindowEdge;
  last?: AggregateWindowEdge;
};

export type AlertRule = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  kind: string;
  title: string;
  threshold: number;
  unit: string;
  windowSeconds?: number;
  channel?: string;
  enabled: boolean;
};

export type AlertRuleRequest = {
  id: string;
  threshold?: number;
  windowSeconds?: number;
  channel?: string;
  enabled?: boolean;
  reason?: string;
};

export type AppConcept = {
  id: string;
  title: string;
  assets: AssetRef[];
};

export type AppEntry = {
  id: string;
  title: string;
  role: string;
};

export type AppGroup = {
  id?: string;
  title: string;
  roles?: string[];
  pages?: string[];
  entries?: unknown;
  groups?: AppGroup[];
  collapsed?: boolean;
  layout?: string;
};

export type AppInfo = {
  id: string;
  title: string;
  version: string;
  reads: string[];
  roles: string[];
  capabilities: CapabilityInfo[];
  inputs: string[];
  uses: string[];
  subscribes: string[];
  provides: string[];
  consumes: string[];
  emits: EffectKind[];
  interfaces: Interface[];
};

export type AppPermissions = {
  app: string;
  title: string;
  reads: string[];
  everyone: string[];
  roles: RolePermissions[];
  objects?: ObjectPermissions[];
};

export type AppSettings = {
  app: string;
  title: string;
  settings: SettingValue[];
};

export type Application = {
  languages?: Record<string, Record<string, string>>;
  profile?: ApplicationProfile;
  header?: ApplicationHeader;
  uiProfile?: string;
  variables?: Record<string, PageVariable>;
  queries?: Record<string, PageQuery>;
  extends?: AssetRef;
  entry?: string;
  replacements?: ApplicationPageReplacement[];
  name: string;
  title: string;
  description?: string;
  icon?: string;
  surface?: string;
  pages: string[];
  groups?: AppGroup[];
  dashboard?: unknown;
  resources?: AssetRef[];
  concepts?: AppConcept[];
};

export type ApplicationAI = {
  resource: AssetBinding;
  placement: string;
  model?: string;
  handoffRole?: string;
  adoptions: string[];
  checkpoints: string[];
  evaluations: ApplicationAIEvaluation[];
  calls: number;
  sharedCalls: number;
  input: number;
  output: number;
  cost: number;
  costUnknown: number;
};

export type ApplicationAIEvaluation = {
  id: string;
  candidate: string;
  state: string;
  model: string;
  quality: number;
  costUsd: number;
};

export type ApplicationAgentBudget = {
  resource: AssetBinding;
  budget: Budget;
};

export type ApplicationArtifact = {
  samples: AssetBinding[];
  ref: AssetRef;
  version: string;
  title: string;
  profile?: ApplicationProfile;
  model: AssetBinding[];
  rules: AssetBinding[];
  pages: AssetBinding[];
  flows: AssetBinding[];
  ai: AssetBinding[];
  integrations: AssetBinding[];
  roles: ApplicationRole[];
  depends: AssetBinding[];
  environment: ApplicationBinding[];
};

export type ApplicationBinding = {
  ref: AssetRef;
  kind: string;
  name?: string;
  credential?: boolean;
};

export type ApplicationData = {
  ref: AssetRef;
  records: number;
  expected?: number;
};

export type ApplicationDecisionTrace = {
  change: string;
  schema: string;
  at: string;
  content?: SchemaVersion;
  versions: ApplicationVersion[];
  definition?: DecisionDefinition;
};

export type ApplicationDiagnostic = {
  application: AssetRef;
  type: string;
  record: string;
  decisions: ApplicationDecisionTrace[];
  runs: ApplicationRun[];
};

export type ApplicationExtension = {
  resource: AssetBinding;
  base: string;
  source?: AssetBinding;
};

export type ApplicationHeader = {
  variant: string;
  title: string;
  logo?: string;
  collapsed?: boolean;
  items: ApplicationHeaderItem[];
};

export type ApplicationHeaderItem = {
  kind: string;
  pages?: string[];
  label?: string;
  text?: string;
  action?: string;
};

export type ApplicationMaintenance = {
  extensions: ApplicationExtension[];
  retention: ApplicationRetention[];
};

export type ApplicationMenuGroup = {
  id?: string;
  title?: string;
  layout?: string;
  collapsed?: boolean;
  entries: ApplicationPage[];
  groups?: ApplicationMenuGroup[];
};

export type ApplicationMonitoring = {
  businessRefusals: number;
  refusalCodes: RefusalCodeCount[];
  accepted: number;
  refused: number;
  constraintFailures: number;
  refusalRate: number;
  runs: ApplicationRunSummary;
  memberQuota?: AIQuota;
  agentBudgets: ApplicationAgentBudget[];
};

export type ApplicationPage = {
  name: string;
  title: string;
  description?: string;
  object?: string;
  kind?: string;
  body?: string;
  report?: string;
  view?: string;
};

export type ApplicationPageReplacement = {
  view: string;
  page: string;
};

export type ApplicationProfile = {
  expectedRecords?: Record<string, number>;
  expectedRuns?: number;
  retention?: Record<string, string>;
  rpo?: string;
  rto?: string;
};

export type ApplicationRecovery = {
  state: string;
  predecessors: string;
  quarantined: boolean;
  scope: string;
  pendingEffects: number;
  failedRuns: number;
};

export type ApplicationRetention = {
  category: string;
  duration: string;
  state: string;
};

export type ApplicationRole = {
  resource: AssetBinding;
  role: string;
  scope?: string;
  readFields?: string[];
  writeFields?: string[];
};

export type ApplicationRun = {
  applications?: AssetBinding[];
  subject?: string;
  id: string;
  kind: string;
  title: string;
  resource?: AssetRef;
  resourceName: string;
  state: string;
  version?: string;
  release?: string;
  dependencies?: string;
  module?: string;
  node?: string;
  error?: string;
  association: string;
  shared: string[];
  created: string;
  aiTokens?: number;
  aiUsd?: number;
  costReported?: boolean;
};

export type ApplicationRunPage = {
  application: AssetRef;
  title: string;
  runs: ApplicationRun[];
  total: number;
  summary: ApplicationRunSummary;
};

export type ApplicationRunSummary = {
  failed: number;
  pendingEffects: number;
  waitingFlows: number;
  aiTokens: number;
  aiUsd: number;
  unmeteredAI: number;
};

export type ApplicationRuntime = {
  ai: ApplicationAI[];
  artifact: ApplicationArtifact;
  state: string;
  scope: string;
  versions: ApplicationVersion[];
  previous?: string;
  data: ApplicationData[];
  runs: number;
  warnings: ApplicationWarning[];
  recovery: ApplicationRecovery;
  monitoring: ApplicationMonitoring;
  maintenance: ApplicationMaintenance;
};

export type ApplicationVersion = {
  version: string;
  release?: string;
  at?: string;
  active: boolean;
};

export type ApplicationView = {
  menu: ApplicationMenuGroup[];
  dashboard?: DashboardBlock[];
  app: string;
  name: string;
  title: string;
  description?: string;
  icon?: string;
  surface?: string;
  source: string;
  package?: string;
  hasDemo?: boolean;
  canLoadDemo?: boolean;
};

export type ApplicationWarning = {
  kind: string;
  resource?: string;
  actual: number;
  expected: number;
};

export type ApplyEditsRequest = {
  key: string;
  step?: string;
};

export type ApprovalRequest = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  action: string;
  title: string;
  app: string;
  target: string;
  requester: string;
  submission: string;
  level: number;
  levels: ApprovalStep[];
  state: "pending" | "approved" | "rejected" | "refused" | "withdrawn";
  outcome?: string;
  rejectedBy?: string;
  release?: string;
};

export type ApprovalStep = {
  title: string;
  approvers: string[];
  all?: boolean;
  count?: number;
  approved: string[];
  due?: string;
  delegates?: Record<string, string>;
  decidedBy?: Record<string, string>;
};

export type ArchivedConversationItem = {
  sessionId: string;
  channelKind: string;
  channelId?: string;
  counterparty?: string;
  resolutionMode: string;
  pickupMs: number;
  hasPickup?: boolean;
  durationMs: number;
  turnCount: number;
  summary: string;
  summaryRefs?: string[];
  startedAt: string;
  closedAt: string;
};

export type AskAction = {
  schema: string;
  reason?: string;
};

export type AssetBinding = {
  ref: AssetRef;
  sourceVersion: string;
};

export type AssetRef = {
  app: string;
  kind: string;
  name: string;
};

export type AssistantChange = {
  field: string;
  label: string;
  value: unknown;
};

export type AssistantConfirmation = {
  callId: string;
  status?: string;
  changeId?: string;
  link?: string;
  error?: string;
};

export type AssistantReply = {
  messages: Message[];
  pending?: AssistantWrite;
  confirmation?: AssistantConfirmation;
  problem?: string;
};

export type AssistantTurn = {
  messages: Message[];
  confirm?: string;
  page?: string;
  channel?: string;
  threadRoot?: string;
};

export type AssistantWrite = {
  call: string;
  tool: string;
  action: string;
  title: string;
  object: string;
  target?: string;
  changes: AssistantChange[];
};

export type Attachment = {
  mediaSet: string;
  item: string;
};

export type AuditCoverage = {
  retainedFrom?: string;
  truncated?: boolean;
};

export type AuditEntry = {
  id?: string;
  at: string;
  member: string;
  app: string;
  action: string;
  target?: string;
};

export type AuditPage = {
  entries: AuditEntry[];
  nextCursor?: string;
  hasMore: boolean;
  coverage: AuditCoverage;
};

export type AuthSession = {
  token?: string;
  accountId: string;
  email: string;
  subject: string;
  tenants: MeTenant[];
};

export type AuthorityDeclaration = Record<string, unknown>;

export type AuthzCollection = {
  decision: Verdict;
  elements: AuthzElement[];
  filtered?: Verdict;
};

export type AuthzElement = {
  record: string;
  decision: Verdict;
};

export type AuthzRequest = {
  principal: string;
  tenant: string;
  kind: "read" | "write" | "create" | "archive" | "action" | "derive" | "export" | "protocol";
  type?: string;
  record?: string;
  fields?: string[];
  action?: string;
  from?: string;
};

export type AvatarUpload = {
  avatar: string;
  contentType: string;
  size: number;
};

export type BackupRequest = {
  status?: string;
  entries?: number;
  bytes?: number;
  error?: string;
  reason?: string;
};

export type BackupStatus = {
  at: string;
  status: string;
  entries: number;
  bytes: number;
  error?: string;
  by?: string;
};

export type BalanceRule = {
  app: string;
  role: string;
  open?: Record<string, string[]>;
};

export type Binding = {
  source: "literal" | "input" | "subject" | "step" | "item" | "index" | "answer";
  step?: string;
  path?: string[];
  value?: unknown;
};

export type BlockPort = {
  id: string;
  title: string;
  direction: string;
  channel: string;
  type: string;
};

export type Boundary = {
  upstream: number;
  downstream: number;
  reason?: string;
};

export type BranchChangeEntry = {
  seq: number;
  at: string;
  by: string;
  type: string;
  id: string;
  project?: string;
  rid?: string;
  op: "create" | "update" | "delete";
  rebased?: boolean;
  base?: unknown;
  spec?: unknown;
};

export type BranchCheck = {
  at: string;
  by: string;
  base: string;
  content: string;
  passed: boolean;
  conflicts: number;
  resources: BranchResourceCheck[];
  graph: BranchGraphCheck;
  simulation?: BranchSimulationCheck;
};

export type BranchCheckRequest = {
  resolutions?: BranchResolution[];
  simulation?: CandidateSimulationRequest;
};

export type BranchChecks = {
  at: string;
  conflicts: BranchResourceDiff[];
  resources: BranchResourceCheck[];
  approved: boolean;
  approval?: string;
  ready: boolean;
  check: BranchCheck;
  simulation?: CandidateSimulation;
};

export type BranchCreateRequest = {
  name: string;
  title: string;
  description?: string;
};

export type BranchDetail = {
  id: string;
  name: string;
  title: string;
  description?: string;
  state: "open" | "proposed" | "merged" | "closed";
  revision: number;
  created: Stamp;
  changed: Stamp;
  changes: number;
  resources: BranchResourceStatus[];
  proposal?: BranchProposal;
  check?: BranchCheck;
  checkStale?: boolean;
  merge?: BranchMerge;
};

export type BranchDiff = {
  resources: BranchResourceDiff[];
  conflicts: number;
};

export type BranchGraphCheck = {
  passed: boolean;
  messages: string[];
  candidate?: string;
  added?: AssetRef[];
  removed?: AssetRef[];
  changed?: AssetRef[];
};

export type BranchMerge = {
  by: string;
  at: string;
  candidate?: string;
  applied?: unknown;
  base?: string;
};

export type BranchMergeRequest = {
  resolutions?: BranchResolution[];
  simulation?: CandidateSimulationRequest;
};

export type BranchMergeResult = {
  branch: BranchDetail;
  candidate?: string;
  candidateError?: string;
  applied: BranchResourceCheck[];
  simulation?: CandidateSimulation;
};

export type BranchProposal = {
  requiredApprovals: number;
  projects?: string[];
  by: string;
  at: string;
  note?: string;
  reviewers: string[];
  reviews: BranchReview[];
  checks?: unknown;
};

export type BranchProposeRequest = {
  reviewers?: string[];
  note?: string;
  resolutions?: BranchResolution[];
  simulation?: CandidateSimulationRequest;
};

export type BranchResolution = {
  type: string;
  id: string;
  path: string;
  take: "branch" | "main";
};

export type BranchResolveRequest = {
  resolutions?: BranchResolution[];
};

export type BranchResourceCheck = {
  type: string;
  id: string;
  rid?: string;
  action: "create" | "edit" | "archive" | "none";
  artifact?: string;
  accepted: boolean;
  message?: string;
  code?: string;
  issues?: FieldIssue[];
};

export type BranchResourceDiff = {
  type: string;
  id: string;
  rid?: string;
  op: "create" | "update" | "delete";
  branch: PathChange[];
  main: PathChange[];
  conflicts: PathConflict[];
  merged?: unknown;
};

export type BranchResourceStatus = {
  type: string;
  id: string;
  rid?: string;
  op: "create" | "update" | "delete";
  changes: number;
  lastSeq: number;
  lastAt: string;
  lastBy: string;
  drifted?: boolean;
};

export type BranchResourceView = {
  type: string;
  id: string;
  project?: string;
  rid?: string;
  op?: "create" | "update" | "delete";
  base?: unknown;
  main?: unknown;
  branch?: unknown;
};

export type BranchReview = {
  by: string;
  at: string;
  decision: "approve" | "changes";
  note?: string;
};

export type BranchReviewRequest = {
  decision: "approve" | "changes";
  note?: string;
};

export type BranchReviewers = {
  people: ProjectPerson[];
  required: number;
};

export type BranchSaveRequest = {
  op?: "create" | "update" | "delete";
  project?: string;
  spec?: unknown;
};

export type BranchSimulationCheck = {
  candidateId?: string;
  passed?: boolean;
  steps: number;
  messages: string[];
};

export type Breaker = {
  destination: string;
  state: string;
  failures: number;
  until?: string;
};

export type Budget = {
  Steps: number;
  Tokens: number;
  Actions: number;
  Cost: number;
};

export type BusinessInputChange = {
  field: string;
  before?: unknown;
  after?: unknown;
};

export type BusinessRefusalEntry = {
  key: string;
  app: string;
  type: string;
  id: string;
  action: string;
  member: string;
  at: string;
  category: string;
  code: string;
  message: string;
  state: string;
  inputs?: unknown;
  issues?: FieldIssue[];
  facts?: BusinessRefusalFact[];
  correctionOf?: string;
  changes?: BusinessInputChange[];
};

export type BusinessRefusalFact = {
  level: string;
  code: string;
  message: string;
  translations?: Record<string, string>;
  step?: string;
  subject: string;
  action: string;
  member: string;
  at: string;
  original: unknown;
  inputs?: Record<string, unknown>;
  record?: string;
  route?: TxnRef;
  escalation?: RefusalEscalation;
};

export type BusinessRefusalPage = {
  records: BusinessRefusalEntry[];
  total: number;
};

export type BusinessTime = {
  at?: string;
  all?: boolean;
};

export type BusinessTxn = {
  subject: string;
  steps: TxnStep[];
  guard?: Expr;
  message?: string;
  reads?: RuleReadSpec;
  confirmation?: Confirmation;
  dispatch?: Dispatch;
  refusals?: Refusal[];
};

export type Calendar = {
  id: string;
  name: string;
  workdays?: number[];
  holidays?: string[];
};

export type CandidateSimulation = {
  actors?: SimulationActor[];
  candidateId: string;
  testId?: string;
  model?: string;
  fixture?: boolean;
  steps: Simulation[];
  recovered: boolean;
  passed?: boolean;
};

export type CandidateSimulationRequest = {
  organization?: OrgSeed;
  roots?: AssetRef[];
  applicationId?: string;
  candidateId?: string;
  actors?: string[];
  sample?: string;
  objectId?: string;
  processId?: string;
  functionId?: string;
  model?: string;
  as?: string;
  at: string;
  steps: SimulationStep[];
  samples?: SimulationSample[];
};

export type Capability = {
  kind: string;
  name: string;
  inputs: ValueSchema;
  outputs: ValueSchema;
  roles: string[];
  side: string;
  parameters?: Field[];
};

export type CapabilityBinding = {
  id: string;
  version: string;
  semantics: string;
  provider: string;
};

export type CapabilityContract = {
  id: string;
  version: string;
  semantics: string;
};

export type CapabilityDescriptor = {
  ref: AssetRef;
  kind: string;
  side: string;
  title: string;
  description: string;
  group: string;
  icon: string;
  tone: string;
  source: string;
  version: string;
  revision?: number;
  target?: string;
  input?: ValueSchema;
  output?: ValueSchema;
  config?: ValueSchema;
  parameters?: Field[];
  effects: string[];
  ports: BlockPort[];
};

export type CapabilityInfo = {
  name: string;
  enabled: boolean;
  actions: string[];
};

export type CapabilityInvocation = {
  ref: AssetRef;
  key: string;
  inputs: unknown;
  target?: string;
  version?: number;
  expectedRevision?: number;
  sources?: string[];
  record?: string;
  bindings?: Record<string, Binding>;
};

export type CapabilityModule = {
  id: string;
  version: string;
  title: string;
  scope: string;
  replacement: string;
  stateFormat?: string;
  provides: CapabilityContract[];
  requires?: CapabilityContract[];
};

export type CapabilityResult = {
  issues?: FieldIssue[];
  ref: AssetRef;
  state: string;
  call?: string;
  result?: unknown;
};

export type CatalogDocument = {
  version: number;
  title?: string;
  packages: PackageCatalogEntry[];
};

export type CatalogLocale = {
  title?: string;
  description?: string;
};

export type CatalogModel = {
  id: string;
  name?: string;
  context?: number;
  free?: boolean;
  priceKnown?: boolean;
  capabilities?: ModelCapabilities;
};

export type Chain = {
  nodes: ChainNode[];
  edges: ChainEdge[];
};

export type ChainEdge = {
  from: string;
  to: string;
};

export type ChainNode = {
  ref: string;
  kind: string;
  title: string;
  state?: string;
  detail?: string;
};

export type ChangeRecord = Record<string, unknown>;

export type ChannelMemberPref = {
  role?: string;
  lastReadSeq: number;
  unreadOverrideSeq?: number;
  muted?: boolean;
  pinned?: boolean;
  group?: string;
};

export type ChannelNavItem = {
  id: string;
  name: string;
  description?: string;
  kind: string;
  orgUnit?: string;
  archived?: boolean;
  pinned?: boolean;
  muted?: boolean;
  group?: string;
  joined?: boolean;
  unreadCount: number;
  mentionCount: number;
  lastMainSeq: number;
  lastMessageAt?: string;
  lastPreview?: string;
  participants?: string[];
  pinnedMessages?: string[];
};

export type ChannelOperationsMetric = {
  channelKind: string;
  bridgeEnabled: boolean;
  totalSessions: number;
  activeSessions: number;
  closedSessions: number;
  pendingHandoffCount: number;
  respondedSessions: number;
  avgPickupMs: number;
  p95PickupMs: number;
  aiResolvedCount: number;
  aiResolutionRate: number;
  humanTakeoverCount: number;
  humanTakeoverRate: number;
  outboundCount?: number;
  outboundFailedCount?: number;
};

export type ChatAnswer = {
  content: string;
  toolCalls?: ToolCall[];
  usage: Usage;
};

export type ChatRequest = {
  model: string;
  messages: Message[];
  tools?: Tool[];
  maxTokens?: number;
  temperature?: number;
  options?: ModelOptions;
  promptCache?: boolean;
  stream?: boolean;
};

export type Citation = {
  document: string;
  title: string;
  chunk: number;
  step: number;
};

export type Collection = {
  status?: string;
  items: Item[];
  complete: boolean;
  withheld?: boolean;
};

export type Column = {
  name: string;
  title: string;
  kind: string;
  type: string;
  field?: string;
  money?: boolean;
};

export type CompositeAnswer = {
  key: string;
  applied: number;
  digest?: string;
};

export type CompositeEdit = {
  expectedRevision?: number;
  schema: string;
  target: EntityRef;
  payload?: unknown;
};

export type CompositionPlan = {
  modules: CapabilityModule[];
  bindings: CapabilityBinding[];
  order: string[];
};

export type CompositionRequest = {
  selection: Record<string, string>;
  reason: string;
  at: string;
  disabledOwners?: string[];
};

export type ComputeFixture = {
  app?: string;
  name: string;
  output?: string;
  error?: string;
  expectState: "completed" | "failed";
  expectOutput?: string;
};

export type ComputeSDK = {
  source: string;
};

export type ComputeSDKRequest = {
  abi?: string;
  input: ValueSchema;
  output: ValueSchema;
};

export type Confirmation = {
  parties: ConfirmationParty[];
  deadlineSeconds: number;
  onPartial: string;
  onExpire: string;
  onComplete: string;
  onPartialAction?: string;
  reviewerRole: string;
};

export type ConfirmationDifference = {
  at: string;
  matched: boolean;
  observed?: unknown;
  error?: string;
};

export type ConfirmationParty = {
  name: string;
  title: string;
  writeback?: string;
  protocol?: string;
  action?: string;
  target?: string;
  compensateWriteback?: string;
  compensateAction?: string;
  reconcile?: ConfirmationRead;
};

export type ConfirmationProgress = {
  name: string;
  title: string;
  state: string;
  intent: string;
  key: string;
  at?: string;
  answer?: unknown;
  reason?: string;
  request?: unknown;
  requestVersion?: number;
  source?: unknown;
  connection?: unknown;
  sourceVersion?: string;
  protocol?: ConfirmationProtocol;
  compensationRequest?: unknown;
  compensation?: string;
  compensationState?: string;
  compensationAt?: string;
  compensationAnswer?: unknown;
  compensationReason?: string;
  reconcileDue?: string;
  differences?: ConfirmationDifference[];
};

export type ConfirmationProtocol = {
  provider: string;
  version: string;
  action: string;
  compensateAction?: string;
};

export type ConfirmationRead = {
  keyInput?: string;
  source: string;
  keyField: string;
  resultField: string;
  expected: unknown;
  everySeconds: number;
};

export type ConfirmationRun = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  subject: string;
  action: string;
  member: string;
  state: "pending" | "partial" | "confirmed" | "expired" | "rejected" | "compensating" | "compensated";
  deadline: string;
  partial: boolean;
  escalated?: boolean;
  definition: Confirmation;
  release?: string;
  assets: ReleaseAsset[];
  input: unknown;
  parties: ConfirmationProgress[];
  reviewers: string[];
  completion?: string;
  completionError?: string;
  withheld?: boolean;
};

export type Connection = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  kind: "http" | "odata" | "postgres";
  address: string;
  secret?: string;
  allowPrivate?: boolean;
  compartments?: string[];
  marking?: "internal" | "confidential" | "restricted";
  state: string;
  requested?: boolean;
  last?: ConnectionCheck;
  definitionVersion?: number;
  published?: string;
  definitionVersions?: string[];
};

export type ConnectionCheck = {
  at: string;
  ok: boolean;
  error?: string;
  detail?: string;
  tables?: ConnectionTable[];
};

export type ConnectionColumn = {
  name: string;
  type: string;
};

export type ConnectionKind = {
  id: string;
  title: string;
  kind: string;
  addressPlaceholder?: string;
};

export type ConnectionKindPage = {
  items: ConnectionKind[];
};

export type ConnectionTable = {
  name: string;
  columns: ConnectionColumn[];
};

export type ConnectorError = {
  at: string;
  input: string;
  error: string;
};

export type ConnectorView = {
  id: string;
  direction: string;
  dataClasses: string[];
  heartbeat: string;
  health: string;
  lastSeen?: string;
  disabled: boolean;
  lastError?: ConnectorError;
};

export type Constraint = {
  name: string;
  kind: "required" | "unique" | "range" | "pattern" | "expression" | "cardinality" | "immutable" | "temporal";
  fields: string[];
  expr?: Expr;
  message: string;
  translations?: Record<string, string>;
  scope?: string;
  level?: "record" | "txn";
  reads?: RuleReadSpec;
};

export type Context = {
  sources?: string[];
  windows?: Record<string, WindowSummary>;
  units?: Record<string, UnitDef>;
  priorBalances?: Record<string, Record<string, Value>>;
  refs: Record<string, Value>;
  sets?: Record<string, Collection>;
  me: string;
  now: string;
  today: string;
  workdays?: number[];
  holidays?: string[];
};

export type ContextView = {
  type: string;
  record: unknown;
  history: RecordChange[];
  references: string[];
  related: Related[];
  links: string[];
  flows: FlowSummary[];
  tasks: TaskSummary[];
};

export type Continuous = {
  Source: string;
  entry?: string;
  Batch: number;
  State: number;
  FrameBytes: number;
  checkpointEvery?: number;
  Window: StreamWindow;
  Intake?: StreamIntake;
  DeadLetter: boolean;
  deadLetterMaxRecords?: number;
  deadLetterTtlMs?: number;
  concurrency?: number;
  aggregate?: StreamAggregate;
  threshold?: StreamThreshold;
  output?: StreamOutput;
  errorPolicy?: string;
  deadLetterRetry?: boolean;
};

export type Contract = {
  stereotype: string;
  client?: string[];
  supplier?: string[];
  basis?: string[];
  extension?: Pair[];
  platform?: boolean;
  note?: string;
};

export type Contribution = {
  key: string;
  view: string;
  surface?: string;
  title?: string;
  kind?: string;
  app?: string;
  source: string;
  state: string;
};

export type ConversationInput = {
  type: string;
  channelKind?: string;
  channelId?: string;
  threadRoot?: string;
  messageId?: string;
  forceReply?: boolean;
  subjectRef?: string;
  counterparty?: string;
  humanMember?: string;
  role?: string;
  speaker?: string;
  text?: string;
  utteranceSeq?: number;
  spokenChars?: number;
  taskId?: string;
  goal?: string;
  targetController?: string;
  seedRefs?: string[];
};

export type ConversationOperationsView = {
  tenant: string;
  window: string;
  channelFilter?: string;
  generatedAt: string;
  totalSessions: number;
  activeSessions: number;
  closedSessions: number;
  pendingHandoffCount: number;
  pendingConfirmCount: number;
  respondedSessions: number;
  avgPickupMs: number;
  p95PickupMs: number;
  aiResolvedCount: number;
  aiResolutionRate: number;
  humanTakeoverCount: number;
  humanTakeoverRate: number;
  hydratedCount: number;
  knowledgeAssistedCount: number;
  channels: ChannelOperationsMetric[];
  attentionQueue?: ActiveConversationItem[];
  recentSummaries?: ArchivedConversationItem[];
};

export type ConversationTask = {
  id: string;
  epoch: number;
  supersedes?: string;
  kind: string;
  goal: string;
  status: string;
  progress?: string;
  summary?: string;
  facts?: Record<string, unknown>;
  refs?: string[];
  pendingWrite?: AssistantWrite;
  confirmation?: TaskConfirmation;
  startedAt: string;
  updatedAt: string;
};

export type ConversationView = {
  id: string;
  channelKind: string;
  channelId?: string;
  threadRoot?: string;
  subjectRef?: string;
  controller: string;
  humanMember?: string;
  counterparty?: string;
  hydrated?: boolean;
  humanTakeover?: boolean;
  startedAt?: string;
  firstInboundAt?: string;
  firstReplyAt?: string;
  closed?: boolean;
  closedAt?: string;
  summary?: string;
  summaryRefs?: string[];
  epoch: number;
  handoffBrief?: string;
  utterances: Utterance[];
  tasks: ConversationTask[];
  updatedAt: string;
};

export type CreateTenantRequest = {
  id: string;
  name: string;
  template?: string;
  admin: string;
  settings?: Record<string, string>;
};

export type CreateWorkspaceAnswer = {
  id: string;
  name: string;
  memberId: string;
  language: string;
  timezone: string;
  installedApps: string[];
  installedPackages: string[];
};

export type CreateWorkspaceRequest = {
  idempotencyKey: string;
  id?: string;
  name: string;
  language?: string;
  timezone?: string;
  packageId?: string;
  packageVersion?: string;
  packageUrl?: string;
  packageSha256?: string;
  libraryUrl?: string;
};

export type CredentialBinding = {
  consumer: string;
  origin: string;
};

export type CredentialCatalog = {
  credentials: CredentialInfo[];
  managedAvailable: boolean;
};

export type CredentialInfo = {
  id: string;
  title: string;
  kind: string;
  source: string;
  reference?: string;
  bindings: CredentialBinding[];
  version: number;
  state: string;
  updatedAt: string;
  updatedBy: string;
};

export type CredentialSealRequest = {
  id: string;
  title: string;
  kind: string;
  source: string;
  reference?: string;
  bindings: CredentialBinding[];
  expectedVersion: number;
  sealed?: string;
  value: string;
};

export type CredentialWrite = {
  id: string;
  title: string;
  kind: string;
  source: string;
  reference?: string;
  bindings: CredentialBinding[];
  expectedVersion: number;
  sealed?: string;
};

export type CustomRole = {
  id: string;
  app: string;
  title: string;
  actions: string[];
};

export type CustomViewDescriptor = {
  package: string;
  namespace: string;
  name: string;
  title: string;
  description?: string;
  surfaces: string[];
  object?: string;
  reads?: string[];
  actions?: string[];
  digest: string;
};

export type DashboardBlock = {
  title: string;
  kind: string;
  object: string;
  domain?: unknown;
  measure?: string;
  group?: string;
};

export type DataSourceBinding = {
  kind: string;
  source: string;
  key: string;
  sourceTime?: string;
  columns: DataSourceColumn[];
};

export type DataSourceColumn = {
  column: string;
  attribute: string;
  strategy?: string;
};

export type DateRange = {
  end: string;
  inclusive?: boolean;
};

export type DecisionDefinition = {
  observation?: ObservationDecisionEvidence;
  definition: AssetBinding;
  contract: SchemaVersion;
  closure?: string;
  dependenciesState: string;
  release?: string;
  dependencies: AssetBinding[];
  applications: AssetBinding[];
};

export type DecisionTrace = {
  kind: string;
  name?: string;
  type?: string;
  id?: string;
  operation?: string;
  expression?: Expr;
  reads?: Context;
  result?: Result;
  request?: AuthzRequest;
  authorization?: Verdict;
  before?: unknown;
  after?: unknown;
  refusal?: string;
};

export type Definition = {
  objectTypeGroup?: ObjectTypeGroup;
  observation?: ObservationDefinition;
  sampleSet?: SampleSet;
  interface?: Interface;
  protocol?: ProtocolReleaseDescriptor;
  contentVersion?: string;
  propertyType?: PropertyType;
  propertyVersions?: Record<string, PropertyType>;
  valueType?: ValueType;
  valueVersions?: Record<string, ValueType>;
  linkType?: LinkType;
  linkVersions?: Record<string, LinkType>;
  ref: AssetRef;
  rid?: string;
  owningProject?: string;
  owningProjectTitle?: string;
  managedBy?: string;
  source: string;
  version: string;
  contractVersion: number;
  requires: AssetRef[];
  provides: Capability[];
  entity?: EntityInfo;
  action?: Action;
  page?: Page;
  application?: Application;
  query?: NamedQuery;
  queryVersions?: Record<string, NamedQuery>;
  flow?: FlowDefinition;
  function?: AIFunction;
  evaluation?: EvaluationSetDescriptor;
  testPlan?: TestPlanDescriptor;
  agent?: AgentReleaseDescriptor;
  operation?: Operation;
};

export type Delivery = {
  at: string;
  app: string;
  action: string;
  target: string;
  subscriber: string;
  outcome: string;
  attempt?: number;
};

export type Dependencies = {
  ref: AssetRef;
  requires: AssetRef[];
  provides: Capability[];
  version: string;
};

export type DependencyView = {
  descriptors: Dependencies[];
  requires: AssetRef[];
  usedBy: AssetRef[];
};

export type DeviceChannelAnswer = {
  deviceId: string;
  title?: string;
  space?: string;
  organ?: string;
  dimension?: string;
  unit?: string;
  deliveryMode?: string;
  state?: string;
  headJob?: DeviceChannelJob;
  queueDepth: number;
  sample?: DeviceLiveSample;
  triggeredWires?: string[];
};

export type DeviceChannelJob = {
  id: string;
  kind: string;
  title: string;
  sourceType?: string;
  sourceId?: string;
  content?: string;
  copies: number;
  sequence: number;
};

export type DeviceChannelRequest = {
  kind: string;
  value?: string;
  unit?: string;
  stable?: boolean;
  event?: string;
  jobId?: string;
  receipt?: string;
  reason?: string;
};

export type DeviceLiveSample = {
  deviceId: string;
  value: string;
  unit?: string;
  dimension?: string;
  stable: boolean;
  event?: string;
  seq: number;
  placementSeq: number;
  proof?: string;
  at: string;
};

export type DeviceSignalAnswer = {
  sample: DeviceLiveSample;
  triggeredWires?: string[];
  queuedJobs: number;
  executedSteps: number;
};

export type DeviceSignalInput = {
  value: string;
  unit?: string;
  stable?: boolean;
  event?: string;
  force?: boolean;
};

export type DirectNavItem = {
  channelId: string;
  memberId: string;
  name: string;
  avatar?: string;
  agent?: boolean;
  online?: boolean;
  statusText?: string;
  statusTone?: string;
  statusUntil?: string;
  quietActive?: boolean;
  unreadCount: number;
  isGroup?: boolean;
  participants?: string[];
  memberCount?: number;
};

export type DirectoryEnumeration = {
  name: string;
  literals: string[];
};

export type DirectoryProperty = {
  name: string;
  type: string;
  many?: boolean;
};

export type DirectoryType = {
  name: string;
  id: string;
  domain: string;
  abstract?: boolean;
  generals?: string[];
  bases?: string[];
  properties?: DirectoryProperty[];
  client?: string[];
  supplier?: string[];
  constraints?: string[];
};

export type Dispatch = {
  command: string;
  target: string;
  payload?: TxnSet[];
  key: string;
  deadlineSeconds: number;
  readback: DispatchRead;
  onStuck: string;
  onFail: string;
  reviewerRole: string;
};

export type DispatchAttempt = {
  number: number;
  intent: string;
  target: string;
  state: string;
  at: string;
  reason?: string;
  answer?: unknown;
  compensation?: boolean;
};

export type DispatchCommand = {
  name: string;
  title: string;
  endpointKind: string;
  writeback: string;
  idempotent: boolean;
  receiverDeduplicates?: boolean;
  compensate?: string;
};

export type DispatchRead = {
  name: string;
  source?: string;
  observation?: string;
  record?: string;
  keyField?: string;
  resultField?: string;
  reasonField?: string;
  states: Record<string, string>;
  everySeconds: number;
};

export type DispatchReading = {
  at: string;
  state: string;
  value?: string;
  reason?: string;
  observed?: unknown;
};

export type DispatchRun = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  subject: string;
  action: string;
  member: string;
  command: DispatchCommand;
  definition: Dispatch;
  target: string;
  key: string;
  state: "pending" | "accepted" | "running" | "completed" | "stuck" | "failed" | "unknown" | "cancelled" | "compensating" | "compensated";
  reason?: string;
  startedAt: string;
  stateAt: string;
  deadline: string;
  readDue: string;
  readback: DispatchReading[];
  attempts: DispatchAttempt[];
  attempt: number;
  intent: string;
  request: unknown;
  source?: unknown;
  connection?: unknown;
  observation?: unknown;
  device?: string;
  compensationCommand?: DispatchCommand;
  compensationRequest?: unknown;
  compensating?: boolean;
  release?: string;
  assets: ReleaseAsset[];
  input: unknown;
  reviewers: string[];
  escalated?: boolean;
  policyApplied?: boolean;
  withheld?: boolean;
};

export type DispatchTarget = {
  id: string;
  title: string;
};

export type Draft = {
  authorization?: string;
  expectedSources?: Record<string, number>;
  evidence?: string;
  accepted?: string;
  rejected?: string;
  result?: string;
  outcome?: string;
  owner?: string;
  definition?: string;
  sources?: Record<string, number>;
  simulation?: string;
  kind: string;
  action: string;
  target: string;
  type?: string;
  payload: string;
  rationale?: string;
  step: number;
};

export type DraftChange = {
  ref: AssetRef;
  prior?: AssetRef;
  type: string;
  id: string;
  title: string;
  variant?: string;
  published: boolean;
  changed: Stamp;
  owner: string;
  fields: DraftChangeField[];
  diagnostic?: string;
};

export type DraftChangeField = {
  name: string;
  before?: unknown;
  after?: unknown;
  removed?: string[];
  retyped?: string[];
};

export type Edge = {
  periods?: Period[];
  structure: string;
  unit: string;
  parent: string;
  relation?: string;
  share?: number;
  from?: string;
  until?: string;
};

export type EditProposal = {
  kind: string;
  edits: ProposedAction[];
  fileRef?: string;
  sha256?: string;
  size?: number;
  summary?: EditProposalSummary;
  conflicts?: number;
  decision?: string;
  decidedBy?: string;
};

export type EditProposalSummary = {
  total: number;
  creates: number;
  updates: number;
  reversals: number;
  types?: Record<string, number>;
};

export type Effect = {
  compensates?: string;
  applications?: AssetBinding[];
  id: string;
  endpoint: string;
  event: string;
  app?: string;
  key?: string;
  target: string;
  at: string;
  state: string;
  agent?: string;
  run?: string;
  attempts: number;
  last?: string;
  due?: string;
  error?: string;
  publicMessage?: string;
  callbackError?: string;
  digest?: string;
  body?: string;
  generation?: number;
  output?: unknown;
  millis?: number;
  withheld?: boolean;
};

export type EffectKind = {
  name: string;
  title: string;
  description: string;
  irreversible?: boolean;
};

export type Element = {
  id: string;
  stereotype: string;
  name: string;
  shortName?: string;
  avatar?: string;
  kind?: string;
  legal?: boolean;
  external?: boolean;
  from?: string;
  until?: string;
  closed?: string;
  calendar?: string;
  owner?: string;
  published?: boolean;
  properties?: Record<string, unknown>;
  periods?: Period[];
  deleted?: boolean;
};

export type EmailCodeAnswer = {
  expiresInSeconds: number;
};

export type EmailCodeRequest = {
  email: string;
};

export type EmailVerifyRequest = {
  email: string;
  code: string;
};

export type EndpointView = {
  id: string;
  kind: string;
  url: string;
  secret?: string;
  events?: string[];
  effects?: string[];
  from?: string;
  notifications?: string[];
  allowPrivate?: boolean;
  irreversible?: boolean;
  pending: number;
  failing: number;
  health: string;
  delivered: number;
};

export type EnterpriseModel = {
  uaf: string;
  scale?: string;
  kinds: Kind[];
  elements: Element[];
  relationships: Relationship[];
  views: View[];
  calendars?: Calendar[];
  tenantLinks?: TenantLink[];
};

export type EnterpriseQueryElement = {
  id: string;
  stereotype: string;
  name: string;
  kind?: string;
  shortName?: string;
  legal?: boolean;
  from?: string;
  until?: string;
  periods?: Period[];
  closed?: boolean;
};

export type EnterpriseQueryResult = {
  elements: EnterpriseQueryElement[];
};

export type EnterpriseReference = {
  type: string;
  field: string;
  fieldTitle: string;
  stereotype?: string;
  id: string;
  name: string;
};

export type EnterpriseReferenceGroup = {
  type: string;
  title: string;
  field: string;
  fieldTitle: string;
  stereotype?: string;
  total: number;
  records: EnterpriseReference[];
};

export type EnterpriseTarget = {
  source: string;
  stereotype: string;
  id: string;
  name: string;
  shortName?: string;
  kind?: string;
  parent?: string;
  root?: string;
  in?: string;
  relation?: string;
  at?: string;
  atKind?: string;
  from?: string;
  until?: string;
  properties?: string[];
};

export type EnterpriseUsage = {
  canDelete: boolean;
  canClose: boolean;
  hasRestrictedUsage: boolean;
  items: EnterpriseUsageItem[];
};

export type EnterpriseUsageItem = {
  kind: string;
  title: string;
  ref?: string;
  field?: string;
  current: boolean;
};

export type EntityInfo = {
  ledger?: LedgerSpec;
  balanceOf?: string;
  inFlight?: string;
  datasources?: DataSourceBinding[];
  localRules?: Record<string, Expr>;
  enterpriseUse?: Expr;
  versioning?: Versioning;
  versionPins?: VersionPinBinding[];
  sets?: RecordSet[];
  constraints?: Constraint[];
  type: string;
  title: string;
  plural: string;
  description?: string;
  synonyms?: string;
  knowledgeFiles?: boolean;
  app: string;
  authorityDomain?: string;
  display: string;
  naming?: string;
  objectView?: ObjectView;
  view?: unknown;
  icon?: string;
  color?: string;
  fields: FieldInfo[];
  standard: string[];
  ask?: AskAction[];
  implements?: string[];
  extends?: string;
  lifecycle?: LifecycleInfo;
};

export type EntityRef = Record<string, unknown>;

export type EphemeralRequest = {
  channel: string;
  kind: string;
};

export type ErrorBody = {
  currentRevision?: number;
  reasonCode?: string;
  message?: string;
  issues?: FieldIssue[];
  code: string;
  status?: number;
  detail?: string;
};

export type EvaluationCase = {
  name: string;
  input: unknown;
  expected: unknown;
};

export type EvaluationPolicy = {
  compareFields?: string[];
  minQuality: number;
  maxCostUsd: number;
  maxLatencyMillis: number;
  cases: EvaluationCase[];
};

export type EvaluationSetDescriptor = {
  name: string;
  title: string;
  function: AssetBinding;
  model?: string;
  policy: EvaluationPolicy;
};

export type Explanation = {
  member: string;
  permission: string;
  app: string;
  roles: string[];
  allowed: string[];
  grants?: Grant[];
  markings?: string[];
  verdict: Verdict;
};

export type Expr = {
  op: string;
  kind: string;
  args?: Expr[];
  lit?: Literal;
  ref?: string;
  path?: string[];
  agg?: Aggregate;
  in?: Expr;
  window?: WindowReference;
};

export type ExpressionIssue = {
  slot: string;
  from: number;
  to: number;
  message: string;
};

export type ExpressionOption = {
  label: string;
  detail?: string;
};

export type ExternalBridgeConfig = {
  provider: string;
  enabled: boolean;
  defaultController: string;
  verifyToken: string;
  outboundUrl?: string;
  webhookPath: string;
  activeRooms: number;
  inboundCount: number;
  outboundCount: number;
  lastInboundAt?: string;
  lastOutboundAt?: string;
};

export type ExternalBridgeDelivery = {
  id: string;
  provider: string;
  channelId: string;
  externalRoomId?: string;
  role: string;
  speaker: string;
  body: string;
  refs?: string[];
  attachments?: MessageAttachment[];
  status: string;
  statusCode?: number;
  error?: string;
  at: string;
};

export type ExternalBridgeInboundInput = {
  eventId?: string;
  externalRoomId?: string;
  roomTitle?: string;
  senderId?: string;
  senderName?: string;
  organization?: string;
  contact?: string;
  body?: string;
  refs?: string[];
  sessionWebhook?: string;
  closeSession?: boolean;
};

export type ExternalBridgeOverview = {
  tenant: string;
  bridges: ExternalBridgeConfig[];
  rooms?: ExternalBridgeRoom[];
  deliveries?: ExternalBridgeDelivery[];
};

export type ExternalBridgeRoom = {
  channelId: string;
  provider: string;
  externalRoomId: string;
  roomTitle?: string;
  senderId?: string;
  senderName: string;
  organization?: string;
  contact?: string;
  sessionWebhook?: string;
  channelInit?: boolean;
  updatedAt: string;
};

export type ExternalBridgeUpdateRequest = {
  enabled?: boolean;
  defaultController?: string;
  outboundUrl?: string;
  rotateToken?: boolean;
};

export type ExternalBridgeWebhookAnswer = {
  ok: boolean;
  provider: string;
  channelId: string;
  sessionId: string;
  controller: string;
  deduplicated?: boolean;
  closed?: boolean;
  summary?: string;
};

export type Field = {
  name: string;
  type: string;
  dimension?: string;
  unitRef?: string;
  required?: boolean;
  description: string;
  choices?: string[];
  ref?: string;
  refType?: string;
  refWhere?: FieldCondition[];
  fields?: Field[];
  stereotype?: string;
  stereotypes?: string[];
  default?: unknown;
  from?: string;
  key?: string;
  label?: string;
  constraints?: InputConstraints;
  valueType?: AssetBinding;
  range?: DateRange;
  group?: string;
  manual?: boolean;
};

export type FieldAnswer = {
  serial?: string;
  expires?: number;
  capability?: string;
  reason?: string;
  binding?: string;
  station?: string;
  source?: string;
  from?: number;
  jobs?: FieldJob[];
  incidents?: boolean;
  incident?: string;
  change?: string;
};

export type FieldChange = {
  field: string;
  before?: unknown;
  after?: unknown;
};

export type FieldCondition = {
  field: string;
  in: string[];
  fromField?: string;
};

export type FieldExpressionCheck = {
  fields: OntologyField[];
  field: OntologyField;
};

export type FieldExpressionDiagnostics = {
  valid: boolean;
  issues: ExpressionIssue[];
  operands: ExpressionOption[];
  defaults: ExpressionOption[];
};

export type FieldFormat = {
  tone: "neutral" | "info" | "success" | "warning" | "danger" | "purple" | "pink" | "teal" | "orange";
  icon?: string;
  label?: string;
};

export type FieldInfo = {
  markings?: MarkingSet;
  aiInput?: boolean;
  sourceType?: "record" | "user-input" | "external-input" | "generated";
  constraints?: InputConstraints;
  range?: DateRange;
  group?: string;
  property?: AssetBinding;
  valueType?: AssetBinding;
  format?: FormatRule[];
  name: string;
  title: string;
  type: "text" | "longtext" | "integer" | "decimal" | "float" | "money" | "quantity" | "date" | "datetime" | "boolean" | "choice" | "reference" | "references" | "member" | "tags" | "lines" | "json" | "attachment";
  dimension?: string;
  unitRef?: string;
  required?: boolean;
  search?: boolean;
  readOnly?: boolean;
  provenance?: "formula" | "from" | "action" | "live";
  fromField?: string;
  default?: string;
  aliasOf?: string;
  aside?: boolean;
  choices?: string[];
  choiceTitles?: string[];
  ref?: string;
  refType?: string;
  refWhere?: FieldCondition[];
  stereotype?: string;
  stereotypes?: string[];
  inverse?: string;
  oneOf?: string;
  knowledge?: boolean;
  read?: string[];
  write?: string[];
  personal?: string;
  help?: string;
  synonyms?: string;
  example?: string;
  when?: FieldCondition;
  fields?: FieldInfo[];
};

export type FieldIssue = {
  businessCode?: string;
  record?: string;
  constraint?: string;
  translations?: Record<string, string>;
  values?: Record<string, unknown>;
  reason?: string;
  code: string;
  message: string;
  path: string[];
  relatedPaths?: string[][];
};

export type FieldJob = {
  id: string;
  scan: string;
};

export type FieldPermission = {
  name: string;
  title: string;
  read?: string[];
  write?: string[];
};

export type FieldRef = {
  name?: string;
  path?: string[];
  slot?: string;
  transform?: string;
};

export type FieldRequest = {
  serial?: string;
  reason?: string;
  kind: string;
  job?: string;
  scan?: string;
  value?: string;
  stable?: boolean;
  started?: number;
  captured?: number;
  first?: number;
  last?: number;
};

export type FlowDefinition = {
  id: string;
  app: string;
  title: string;
  version: number;
  start: string[];
  steps: FlowStep[];
};

export type FlowStep = {
  name: string;
  title: string;
  kind: "action" | "wait" | "ask" | "subflow" | "fork" | "agent" | "transform" | "branch" | "foreach" | "compute" | "ai" | "end" | "break" | "continue";
  next: string[];
  chooses?: boolean;
};

export type FlowSummary = {
  id: string;
  flow: string;
  state: string;
  trace: TraceLine[];
};

export type Folder = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  project: string;
  parent?: string;
};

export type FormatRule = {
  when: Expr;
  tone: "neutral" | "info" | "success" | "warning" | "danger" | "purple" | "pink" | "teal" | "orange";
  icon?: string;
  label?: string;
};

export type Frame = {
  node: string;
  index: number;
  item?: unknown;
};

export type FunctionFixture = {
  output: string;
  inputTokens: number;
  outputTokens: number;
  expectState: "ready" | "rejected";
  expectOutput?: string;
};

export type FunctionRef = {
  app?: string;
  name: string;
  version: number;
};

export type FunctionRun = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  trainingAuthorization?: string;
  trainingSources?: Record<string, number>;
  sourceValues?: Record<string, unknown>;
  sourceRevision?: number;
  decision?: "pending" | "adopted" | "rejected" | "expired";
  expiresAt?: string;
  reviewers?: string[];
  decidedBy?: string;
  decidedAt?: string;
  adoptedAction?: string;
  adoptedChange?: string;
  amendments?: unknown;
  engine?: string;
  fileRef?: string;
  outputSha256?: string;
  outputSize?: number;
  proposalSummary?: EditProposalSummary;
  applications?: AssetBinding[];
  question?: string;
  history?: string[];
  function: string;
  app?: string;
  contract: AIFunction;
  version: number;
  member: string;
  source: string;
  state: "pending" | "ready" | "rejected";
  output?: string;
  code?: string;
  reason?: string;
  definition: string;
  dependencies: string;
  model: string;
  inputHash: string;
  release?: string;
  metered?: boolean;
  tokensReported?: boolean;
  inputTokens?: number;
  outputTokens?: number;
  costReported?: boolean;
  costUsd?: number;
  latencyMillis?: number;
  servedModel?: string;
  sources: string[];
  withheld?: boolean;
};

export type Grant = {
  app: string;
  role: string;
  unit?: string;
  structure?: string;
  from?: string;
  until?: string;
  by?: string;
  reason?: string;
  at?: string;
};

export type HealthCondition = {
  name: string;
  ready: boolean;
  detail?: string;
};

export type HistogramBucket = {
  lower: string;
  upper: string;
  upperInclusive: boolean;
  count: number;
};

export type HistogramQuery = {
  field: string;
  bins: number;
};

export type HistogramResult = {
  field: string;
  requestedBins: number;
  valid: number;
  missing: number;
  minimum: string;
  maximum: string;
  buckets: HistogramBucket[];
};

export type Hit = {
  type: string;
  typeTitle?: string;
  id: string;
  title: string;
  group: string;
  resource?: ResourceEntry;
};

export type HostArtifactView = {
  candidate: string;
  active?: boolean;
  digest?: string;
  size: number;
  assets: number;
  verified: boolean;
  note?: string;
};

export type HostComposition = {
  current: Record<string, string>;
  desired: Record<string, string>;
  available: CapabilityModule[];
  state: string;
  reason?: string;
  owners: CapabilityModule[];
  disabledOwners: string[];
  desiredDisabledOwners: string[];
  storage: CapabilityModule;
};

export type HostOverview = {
  now: string;
  tenants: HostTenantView[];
  alerts?: OperationalAlert[];
  diskFreeBytes: number;
  diskFreePercent: number;
  admins: number;
};

export type HostTenantView = {
  id: string;
  healthStatus?: string;
  quarantined?: boolean;
  fault?: string;
  lifecycle?: string;
  deletedAt?: string;
  graceUntil?: string;
  plan?: string;
  quota?: TenantQuota;
  usage?: TenantUsageSummary;
  laneWaiters: number;
  laneHeldMillis: number;
  slowHoldMillis?: number;
  slowHoldHolder?: string;
  requests: number;
  errors: number;
  errorRate: number;
  lastBackup?: BackupStatus;
  alerts?: OperationalAlert[];
  apps: string[];
  members: number;
  audit: number;
  activeRelease?: string;
  candidates: number;
  support: number;
  failedWork: number;
  connectors: number;
  started?: string;
};

export type Identity = {
  token: string;
  tenant: string;
  member: string;
  roles: Record<string, string>;
};

export type IdentityEntry = {
  subject: string;
  workspaces: MeTenant[];
  invitations: PendingWorkspace[];
  recoverable?: RecoverableWorkspace[];
  canCreate: boolean;
};

export type ImageRegion = {
  id: string;
  label: string;
  x: number;
  y: number;
  width: number;
  height: number;
};

export type ImageRegionsRequest = {
  hash: string;
  regions: ImageRegion[];
};

export type ImpactItem = {
  id: string;
  kind: string;
  project?: string;
  title: string;
  distance: number;
  status: string;
};

export type ImplementationInfo = {
  id: string;
  title: string;
  kind: string;
  origins: string[];
  credential?: string;
  state?: string;
};

export type ImportRow = {
  row: number;
  id: string;
  action: string;
  outcome: string;
  error?: ErrorBody;
};

export type ImportSheet = {
  columns: string[];
  rows: string[][];
};

export type ImportWorkspaceAnswer = {
  id: string;
  name: string;
  entries: number;
  artifacts: number;
  recordsDigest: string;
  historyDigest: string;
  balancesDigest: string;
  credentialsExcluded: boolean;
};

export type InboxFollowUp = {
  type: string;
  id: string;
  kind: string;
  due: string;
};

export type InboxItemTask = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  title: string;
  body?: string;
  withheld?: boolean;
  ref?: string;
  app: string;
  key?: string;
  candidates: string[];
  assignee?: string;
  due?: string;
  state: "open" | "done" | "canceled";
  answers?: string[];
  answer?: string;
  dispatch?: WorkDispatch;
  queue?: string;
  answerTitles?: string[];
};

export type InboxListItem = {
  id: string;
  kind: string;
  title: string;
  body?: string;
  ref?: string;
  from: string;
  sourceApp: string;
  actorKind?: string;
  actorName?: string;
  actorMember?: string;
  intent: string;
  contextBody?: string;
  at: string;
  unread: boolean;
  open: boolean;
  archived?: boolean;
  snoozedUntil?: string;
  task?: InboxItemTask;
  note?: Notification;
  record?: InboxFollowUp;
  delivery?: string;
  routeReason?: string;
  occurrences?: number;
};

export type InboxListPage = {
  items: InboxListItem[];
  nextCursor?: string;
  unread: Record<string, number>;
};

export type InboxSummary = {
  unread: number;
  alerts?: number;
  muted?: string[];
};

export type InboxTask = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  title: string;
  body?: string;
  withheld?: boolean;
  ref?: string;
  app: string;
  key?: string;
  candidates: string[];
  assignee?: string;
  due?: string;
  state: "open" | "done" | "canceled";
  answers?: string[];
  answer?: string;
  dispatch?: WorkDispatch;
  queue?: string;
  answerTitles?: string[];
};

export type InputConstraints = {
  min?: number;
  max?: number;
  exclusiveMin?: boolean;
  exclusiveMax?: boolean;
  minLength?: number;
  maxLength?: number;
  before?: string;
  after?: string;
  earliest?: string;
  latest?: string;
  inclusive?: boolean;
  dateTime?: boolean;
  pattern?: string;
};

export type InputOption = {
  id: string;
  name: string;
  unit?: string;
};

export type InputOptions = {
  manual?: boolean;
  items: InputOption[];
};

export type InstalledPackage = {
  id: string;
  version: string;
  namespace: string;
  space?: string;
  title?: string;
  state: string;
  contributions?: PackageContribution[];
  digest?: string;
  artifact?: string;
  installedAt?: string;
  changedAt?: string;
  retained?: RetainedArtifact[];
  demoRecords?: string[];
  demoCleared?: boolean;
  migration?: PackageMigrationState;
};

export type IntegrationEffect = {
  id: string;
  endpoint: string;
  event: string;
  state: string;
  due: string;
  last?: string;
  error?: string;
};

export type IntegrationExecution = {
  id: string;
  member: string;
  scopes?: string[];
  pending?: boolean;
  snapshot: string;
  inputs?: Record<string, number>;
};

export type Interface = {
  name: string;
  title: string;
  description?: string;
  fields: InterfaceField[];
};

export type InterfaceField = {
  name: string;
  type: string;
  title: string;
};

export type InterfaceRecord = {
  type: string;
  id: string;
  record: Record<string, unknown>;
};

export type InterfaceRecordPage = {
  records: InterfaceRecord[];
  total: number;
};

export type Invitation = {
  state: string;
  invitedBy: string;
  created: string;
  expires?: string;
  accepted?: string;
};

export type InviteLinkGrant = {
  app: string;
  role: string;
};

export type InviteLinkPreview = {
  workspace: MeTenant;
  label?: string;
  grants?: InviteLinkGrant[];
  expires: string;
};

export type InviteLinkView = {
  id: string;
  label?: string;
  token?: string;
  grants?: InviteLinkGrant[];
  createdBy: string;
  created: string;
  expires: string;
  state: string;
  expired: boolean;
  acceptedCount: number;
};

export type Issue = {
  code: string;
  at: string;
  message: string;
};

export type Item = {
  id: string;
  fields: Record<string, Value>;
};

export type JointDraftRef = {
  kind: string;
  id: string;
};

export type Kind = {
  id: string;
  name: string;
  kind: string;
  matrix?: boolean;
  owner?: string;
};

export type KnowledgeIndexStatus = {
  needsRebuild?: boolean;
  active: string;
  preparing: string;
  total: number;
  completed: number;
  dimensions?: number;
  ready: boolean;
  problem?: string;
};

export type LaneHealth = {
  holder?: string;
  heldSeconds: number;
  waiters: number;
  lastSlow?: LaneHold;
};

export type LaneHold = {
  holder: string;
  seconds: number;
  at: string;
};

export type Layer = {
  name: string;
  allowed: boolean;
  reason: string;
  role?: string;
  policy?: string;
};

export type LedgerBalance = {
  name: string;
  keys: string[];
  measures: string[];
  constraints?: Constraint[];
};

export type LedgerCloseRecord = {
  type: string;
  id: string;
  field: string;
};

export type LedgerSpec = {
  closedBefore?: string;
  closedBeforeRecord?: LedgerCloseRecord;
  balances: LedgerBalance[];
};

export type LifecycleInfo = {
  field: string;
  initial: string;
  states: State[];
  transitions: TransitionInfo[];
};

export type LifecycleRequest = {
  action: string;
  reason?: string;
};

export type Limit = {
  member: string;
  dailyTokens?: number;
  perMinute?: number;
};

export type Lineage = {
  nodes: LineageNode[];
  edges: LineageEdge[];
  groups?: LineageGroup[];
  scope: LineageScope;
  basis: LineageBasis;
  total: LineageTotal;
  returned: LineageTotal;
  truncated: boolean;
  truncationReasons?: string[];
  unreadable?: LineageUnreadable[];
  coverage: LineageCoverage;
  impact?: LineageImpact;
  fieldNodes?: LineageFieldNode[];
  fieldEdges?: LineageFieldEdge[];
  generatedAt: string;
};

export type LineageBasis = {
  generation: number;
  preview: string;
  guard: string;
  builtAt: string;
};

export type LineageCoverage = {
  markingsComplete: boolean;
  statusComplete: boolean;
  fieldsComplete: boolean;
};

export type LineageEdge = {
  id: string;
  from: string;
  to: string;
  role: string;
  occurrence?: number;
  declaredBy?: string[];
  consumedVersion?: number;
  currentVersion?: number;
  stale?: boolean;
  crossesProject?: boolean;
  unresolved?: boolean;
};

export type LineageFieldEdge = {
  id: string;
  from: string;
  to: string;
  operation: string;
  step?: number;
  occurrence?: number;
  certainty: string;
};

export type LineageFieldNode = {
  id: string;
  node: string;
  kind: string;
  record?: string;
  project?: string;
  name: string;
  title: string;
  certainty: string;
};

export type LineageGroup = {
  project: string;
  resources: number;
  byKind: Record<string, number>;
  stale: number;
  failed: number;
  neverRun: number;
  unreadable: number;
  crossIn: number;
  crossOut: number;
  unconnected: number;
  updated?: string;
  guard?: string;
};

export type LineageImpact = {
  upstream: number;
  downstream: number;
  byKind: Record<string, number>;
  byProject: Record<string, number>;
  stale: number;
  failed: number;
  fields: number;
  items: ImpactItem[];
  atLeast: boolean;
};

export type LineageNode = {
  id: string;
  kind: string;
  record?: string;
  rid?: string;
  project?: string;
  name: string;
  title: string;
  state?: string;
  status: string;
  staleReasons?: string[];
  declared?: string;
  effective?: string;
  guard?: string;
  markingStatus: string;
  definitionVersion?: number;
  executionVersion?: number;
  datasetVersion?: number;
  rows?: number;
  at?: string;
  errorCode?: string;
  canOpen: boolean;
  canReadData: boolean;
  connected: boolean;
  distance?: number;
  boundary?: Boundary;
  unreadable?: boolean;
};

export type LineageScope = {
  mode: string;
  project?: string;
  focus?: string;
  direction?: string;
  depth?: number;
  branch?: string;
};

export type LineageTotal = {
  nodes: number;
  edges: number;
};

export type LineageUnreadable = {
  reason: string;
  count: number;
};

export type Link = {
  from: string;
  to: string;
  by: string;
  at: string;
};

export type LinkTraversal = {
  binding: AssetBinding;
  direction: string;
  id: string;
};

export type LinkType = {
  roles?: string[];
  name: string;
  title: string;
  description: string;
  parent: AssetRef;
  child: AssetRef;
  via: string;
  forward: string;
  reverse: string;
  storage: string;
  cardinality: string;
  required: boolean;
  deletePolicy: string;
};

export type Listener = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  connector: string;
  path: string;
  secret: string;
  enabled: boolean;
  state: string;
  definitionVersion?: number;
  published?: string;
  definitionVersions?: string[];
};

export type ListingUpload = {
  package: string;
  version: string;
  sha256: string;
  contentBase64: string;
};

export type Literal = {
  value: unknown;
  element?: string;
};

export type LiveQueryFrame = {
  sequence: number;
  results: LiveQueryResult[];
};

export type LiveQueryResult = {
  path: string;
  status: number;
  body: unknown;
};

export type LogPolicyView = {
  app: string;
  level: string;
  retentionDays: number;
  debugUntil?: string;
  reason?: string;
};

export type LoopFrame = {
  items?: unknown[];
  outer?: string[];
  next: number;
  results?: Record<string, unknown>;
  state?: unknown;
  while?: boolean;
};

export type Marking = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  rid: string;
  title: string;
  classification: boolean;
  cleared?: boolean;
  canDeclassify?: boolean;
  members?: string[];
  teams?: string[];
  declassifiers?: string[];
  declassifierTeams?: string[];
};

export type MarkingSet = {
  level?: string;
  compartments?: string[];
};

export type MeTenant = {
  id: string;
  name?: string;
};

export type MeView = {
  tenantId: string;
  principalId: string;
  profile: Member;
  apps: AppEntry[];
  tenants: MeTenant[];
  language: string;
  languages: string[];
  preferred?: string;
  currency: string;
  account: Account;
  tenant: TenantRecord;
  hostAdmin?: boolean;
};

export type MediaItem = {
  hash: string;
  name: string;
  contentType: string;
  size: number;
  by: string;
  at: string;
};

export type MediaSet = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  definitionVersion?: number;
  published?: string;
  definitionVersions?: string[];
  description?: string;
  version: number;
  items: MediaItem[];
};

export type MediaSetVersion = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  mediaSet: string;
  version: number;
  items: MediaItem[];
  by: string;
  at: string;
  requestKey?: string;
};

export type Member = {
  aiCaller?: unknown;
  markings?: string[];
  declassifications?: string[];
  id: string;
  tenant: string;
  roles: Record<string, string>;
  grants?: Grant[];
  status?: string;
  invitation?: Invitation;
  scopes?: string[];
  agent?: boolean;
  language?: string;
  timezone?: string;
};

export type MemberOption = {
  id: string;
  name: string;
  avatar?: string;
};

export type MemberView = {
  aiCaller?: unknown;
  markings?: string[];
  declassifications?: string[];
  id: string;
  tenant: string;
  roles: Record<string, string>;
  grants?: Grant[];
  status?: string;
  invitation?: Invitation;
  scopes?: string[];
  agent?: boolean;
  language?: string;
  timezone?: string;
  subjects: string[];
  profile: Profile;
  scheduledGrants?: Grant[];
  expiredGrants?: Grant[];
};

export type Membership = {
  periods?: Period[];
  party: string;
  unit: string;
  role: string;
  primary?: boolean;
  from?: string;
  until?: string;
};

export type MentionEntry = {
  id: string;
  channel: string;
  channelName?: string;
  threadRoot?: string;
  by: string;
  at: string;
  body?: string;
};

export type Message = {
  role: string;
  content: string;
  toolCalls?: ToolCall[];
  toolCallId?: string;
};

export type MessageAttachment = {
  mediaSet?: string;
  item?: string;
  hash?: string;
  id?: string;
  name: string;
  mime: string;
  size: number;
  width?: number;
  height?: number;
};

export type MessageEffect = {
  channel: string;
  body?: string;
  includeRecord?: boolean;
  refs?: string[];
  mentions?: string[];
};

export type MessageFeedItem = {
  id: string;
  channel: string;
  channelName: string;
  channelKind: string;
  message: MessageItemView;
  unread?: boolean;
};

export type MessageFeedPage = {
  items: MessageFeedItem[];
  people?: Record<string, string>;
  nextCursor?: string;
};

export type MessageItemView = {
  id: string;
  channel: string;
  seq: number;
  by: string;
  at: string;
  kind: string;
  body?: string;
  replyTo?: string;
  replyPreview?: MessageReplyPreview;
  threadRoot?: string;
  threadTopic?: string;
  replyCount?: number;
  lastReplyAt?: string;
  repliers?: string[];
  refs?: string[];
  mentions?: string[];
  attachments?: MessageAttachment[];
  reactions?: Record<string, string[]>;
  pollId?: string;
  questionId?: string;
  caller?: AICaller;
  editedAt?: string;
  retractedAt?: string;
  pinned?: boolean;
};

export type MessageMemberEntry = {
  id: string;
  name: string;
  avatar?: string;
  agent?: boolean;
  online?: boolean;
  statusText?: string;
  statusTone?: string;
  statusUntil?: string;
  quietActive?: boolean;
};

export type MessageReplyPreview = {
  by: string;
  body: string;
};

export type MessageSearchHit = {
  id: string;
  channel: string;
  channelName?: string;
  threadRoot?: string;
  by: string;
  at: string;
  body?: string;
};

export type MessageStreamView = {
  channel: ChannelNavItem;
  member?: ChannelMemberPref;
  lastReadSeq: number;
  messages: MessageItemView[];
  scheduled?: ScheduledMessageView[];
  polls?: Record<string, PollView>;
  people?: Record<string, string>;
  typing?: string[];
  hasOlder?: boolean;
  hasNewer?: boolean;
};

export type MessagesSidebarView = {
  selfChannelId: string;
  channels: ChannelNavItem[];
  directs: DirectNavItem[];
  agents?: MessageMemberEntry[];
};

export type MessagesSummaryView = {
  unreadChannels: number;
  unreadDirect: number;
  unreadMentions: number;
};

export type Metamodel = {
  version: string;
  uri: string;
  domains: string[];
  profile: ProfileEntry[];
  stereotypes: Record<string, DirectoryType>;
  enumerations: Record<string, DirectoryEnumeration>;
  views: Viewpoint[];
  contracts: Contract[];
};

export type MigrationManifest = {
  at: string;
  from: string;
  to: string;
  key: string;
  member: string;
  types: MigrationType[];
};

export type MigrationResult = {
  from: string;
  to: string;
  key: string;
  types: MigrationType[];
};

export type MigrationType = {
  type: string;
  rows: number;
  written: number;
  refused?: ImportRow[];
};

export type Model = {
  provider: string;
  model: string;
  access: string;
  dailyTokens?: number;
  capabilities?: ModelCapabilities;
  defaults?: ModelOptions;
  revision?: number;
};

export type ModelBinding = {
  type: string;
  fields?: FieldRef[];
  relation?: ModelRelation;
  set?: ModelRecordSet;
  where?: Expr[];
  label?: Expr;
  options?: OptionsRef;
  visibility?: "hide" | "mark";
};

export type ModelCapabilities = {
  source: string;
  observedAt: string;
  purposes?: string[];
  inputTokens?: number;
  outputTokens?: number;
  contextTokens?: number;
  tools?: boolean;
  structured?: boolean;
  thinkingModes?: string[];
  effortLevels?: string[];
  declaredThinkingModes?: string[];
  parameters?: string[];
  inputModalities?: string[];
  outputModalities?: string[];
  adapter?: string;
};

export type ModelChoice = {
  model: Model;
  effective?: AIModelBinding;
  problem?: string;
  purposeUnknown?: boolean;
  references?: string[];
};

export type ModelOptions = {
  inputTokens?: number;
  maxTokens?: number;
  thinking?: string;
  effort?: string;
};

export type ModelRecordSet = {
  recordVariable?: string;
  name?: string;
  query?: AssetBinding;
};

export type ModelRelation = {
  parentType: string;
  parentSelection?: string;
  field: string;
  name?: string;
};

export type ModelRule = {
  action: AssetRef;
  inputs?: Record<string, string>;
};

export type ModelSelection = {
  purpose: string;
  default: string;
  defaultProblem?: string;
  resolvedDefault?: string;
  options: ModelOptions;
  models: ModelChoice[];
};

export type ModelViewBinding = {
  model: ModelBinding;
  roles?: Record<string, FieldRef>;
  expressions?: Record<string, Expr>;
};

export type MonitoringAlert = {
  id: string;
  source?: "incident" | "automation";
  kind?: string;
  severity?: "critical" | "warning" | "info";
  state?: "open" | "active";
  title: string;
  object?: string;
  repeat: boolean;
  message: string;
  role: string;
  value?: number;
  threshold?: number;
  unit?: string;
  openedAt?: string;
};

export type MonitoringCoverage = {
  source: string;
  readable: boolean;
  basis: "latest" | "current" | "retained";
  limitation?: string;
};

export type MonitoringOverview = {
  failedRuns: number;
  delayedSyncs: number;
  failedDeliveries: number;
};

export type MonitoringRetryTarget = {
  type: string;
  id: string;
};

export type MonitoringRows = {
  read: number;
  created: number;
  updated: number;
  failed: number;
  archived: number;
};

export type MonitoringRun = {
  type: "sync" | "build" | "automation" | "function" | "delivery";
  id: string;
  source: "source" | "pipeline" | "code" | "projection" | "function" | "compute" | "work" | "effect" | "flow" | "agent";
  title: string;
  resourceRef?: AssetRef;
  recordRef?: string;
  when?: string;
  status: "ok" | "failed" | "pending" | "running" | "warning" | "paused" | "cancelled" | "unknown";
  ownerStatus?: string;
  retryable: boolean;
  retrySchema?: string;
  retryTarget?: MonitoringRetryTarget;
  retrySchemaVersion?: SchemaVersion;
  retryKind?: "retry" | "rerun";
  delayed?: boolean;
  rows?: MonitoringRows;
  inputVersion?: number;
  outputVersion?: number;
};

export type MonitoringRunPage = {
  runs: MonitoringRun[];
  total: number;
  offset: number;
  limit: number;
  overview: MonitoringOverview;
  coverage: MonitoringCoverage[];
};

export type MonitoringView = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  title: string;
  family?: "runs" | "logs";
  query?: string;
  time?: "15m" | "1h" | "24h" | "7d" | "30d" | "custom";
  from?: string;
  to?: string;
  columns?: string;
  density?: "compact" | "comfortable";
  type?: "sync" | "build" | "automation" | "function" | "delivery";
  status?: "ok" | "failed" | "pending" | "running" | "warning" | "paused" | "cancelled" | "unknown";
  owner: string;
};

export type NamedQuery = {
  name: string;
  title: string;
  description: string;
  object: string;
  interface?: string;
  interfaceShape?: Interface;
  implementations?: string[];
  by?: string;
  domain?: unknown;
  filter?: Expr;
  sort?: string[];
  limit?: number;
};

export type NodePosition = {
  x: number;
  y: number;
};

export type Note = {
  entity: string;
  by: string;
  at: string;
  title?: string;
  text: string;
};

export type Notification = {
  id: string;
  member: string;
  app: string;
  category?: "mention" | "assignment" | "system";
  title: string;
  body?: string;
  ref?: string;
  key?: string;
  at: string;
  read: boolean;
  withheld?: boolean;
};

export type NotificationEffect = {
  title: string;
  body: string;
  role?: string;
  field?: string;
};

export type ObjectCardAction = {
  schema: string;
  allowed: boolean;
  reason?: string;
  inputs?: Record<string, unknown>;
};

export type ObjectCardItem = {
  ref: string;
  type: string;
  id: string;
  readable: boolean;
  reason?: string;
  archived?: boolean;
  revision?: number;
  values?: Record<string, unknown>;
  refs?: Record<string, Record<string, string>>;
  restricted?: string[];
  actions?: ObjectCardAction[];
};

export type ObjectCardsAnswer = {
  cards: Record<string, ObjectCardItem>;
};

export type ObjectCardsRequest = {
  refs: string[];
};

export type ObjectChange = {
  path: string;
  change: "added" | "removed" | "changed";
  from?: unknown;
  to?: unknown;
};

export type ObjectPermissions = {
  type: string;
  title: string;
  defaultScope?: string;
  roleScopes?: Record<string, string>;
  ownerField?: string;
  unitField?: string;
  structure?: string;
  participants?: boolean;
  through?: boolean;
  fields?: FieldPermission[];
};

export type ObjectPublishField = {
  field: string;
  change: "removed" | "typeChanged";
  from: string;
  to?: string;
  records: number;
};

export type ObjectPublishImpact = {
  revision: number;
  records: number;
  fields: ObjectPublishField[];
};

export type ObjectSet = {
  object?: string;
  interface?: string;
  ids?: string[];
  filter?: Expr;
  parameters?: Record<string, Value>;
  domain?: unknown;
  search?: string;
  around?: SearchAround;
  union?: ObjectSet[];
  intersect?: ObjectSet[];
  subtract?: ObjectSet[];
  archived?: boolean;
  asOf?: BusinessTime;
};

export type ObjectSetCount = {
  count: number;
  partial?: boolean;
};

export type ObjectSetRequest = {
  set: ObjectSet;
  sort?: string[];
  offset?: number;
  limit?: number;
  groups?: string[];
  from?: string;
  to?: string;
  dateField?: string;
  measures?: string[];
  window?: AggregateWindowQuery;
  histogram?: HistogramQuery;
  maxRows?: number;
  collection?: RecordSetRef;
  format?: boolean;
};

export type ObjectTypeGroup = {
  name: string;
  title: string;
  description?: string;
  members: AssetRef[];
};

export type ObjectView = {
  application: AssetRef;
  page: AssetRef;
};

export type Observation = {
  id: string;
  at: string;
  level: "debug" | "info" | "warn" | "error";
  source: "request" | "submit" | "run" | "worker" | "data" | "app";
  tenant: string;
  member?: string;
  app?: string;
  route?: string;
  requestId?: string;
  traceId?: string;
  spanId?: string;
  runId?: string;
  resource?: string;
  submissionId?: string;
  changeId?: string;
  outcome?: "ok" | "refused" | "failed" | "pending";
  message: string;
  attributes?: Record<string, string>;
};

export type ObservationCoverage = {
  availableSince: string;
  completeUntil: string;
  truncated: boolean;
  good: number;
  bad: number;
  uncertain: number;
  stale: number;
};

export type ObservationDecision = {
  mode?: "summary" | "intervals";
  when: Expr;
  action: AssetRef;
  inputs: Record<string, Expr>;
};

export type ObservationDecisionEvidence = {
  key: string;
  definition: AssetBinding;
  record: string;
  device: string;
  signal: string;
  window: WindowSummary;
  intervals?: ObservationIntervalResult;
};

export type ObservationDefinition = {
  name: string;
  title: string;
  description?: string;
  connection: AssetRef;
  object: AssetRef;
  deviceField?: string;
  subjectBinding?: ObservationSubjectBinding;
  signal: string;
  unit: string;
  path: string;
  windowSeconds: number;
  expectedRetentionSeconds: number;
  expectedGranularitySeconds: number;
  roles: string[];
  scheduled?: boolean;
  requireComplete?: boolean;
  decision?: ObservationDecision;
  intervals?: ObservationIntervals;
};

export type ObservationEvaluate = {
  record: string;
  until: string;
  key: string;
};

export type ObservationEvaluation = {
  observation?: ObservationResult;
  matched: boolean;
  receipt?: SubmissionAnswer;
  reused?: boolean;
};

export type ObservationFence = {
  frame: string;
  minX?: number;
  minY?: number;
  maxX?: number;
  maxY?: number;
  poly?: ObservationVertex[];
};

export type ObservationHealth = {
  enabled: boolean;
  pending: number;
  dropped: number;
  written: number;
  writeFailures: number;
  purged: number;
  quotaBytes: number;
  retainedFrom?: string;
  lastWrite?: string;
  lastPurge?: string;
  available: boolean;
};

export type ObservationInfo = {
  ref: AssetRef;
  version: string;
  definition: ObservationDefinition;
};

export type ObservationIngestAnswer = {
  accepted: number;
  revision: string;
};

export type ObservationIngestRequest = {
  samples: ObservationSampleInput[];
};

export type ObservationInterval = {
  since: string;
  until: string;
  openStart?: boolean;
  openEnd?: boolean;
};

export type ObservationIntervalResult = {
  version: string;
  revision: string;
  since: string;
  until: string;
  ready: boolean;
  count: number;
  intervals: ObservationInterval[];
  unknown: ObservationUnknown[];
};

export type ObservationIntervals = {
  valueKind: "decimal" | "float" | "choice" | "boolean" | "pose";
  fence?: ObservationFence;
  when: Expr;
  maxGapSeconds: number;
  latePolicy: "reject" | "correct";
  latenessSeconds: number;
  maxIntervals: number;
};

export type ObservationLogCoverage = {
  retainedFrom?: string;
  filtered?: boolean;
  sampled?: boolean;
  truncated?: boolean;
  dropped: number;
};

export type ObservationPage = {
  entries: Observation[];
  nextCursor?: string;
  hasMore: boolean;
  coverage: ObservationLogCoverage;
};

export type ObservationPoint = {
  at: string;
  value: string;
};

export type ObservationRead = {
  record: string;
  since: string;
  until: string;
  knownAt?: string;
  mode: string;
  limit?: number;
};

export type ObservationResult = {
  ref: AssetRef;
  version: string;
  object: AssetRef;
  record: string;
  device: string;
  segments?: ObservationSegment[];
  knownAt?: string;
  signal: string;
  window: WindowSummary;
  points?: ObservationPoint[];
  sources: string[];
  matched?: boolean;
  coverage?: ObservationCoverage;
  latest?: ObservationSample;
  intervals?: ObservationIntervalResult;
};

export type ObservationSample = {
  device: string;
  signal: string;
  type: string;
  value?: unknown;
  unit?: string;
  quality: string;
  at: string;
  receivedAt: string;
  reason?: string;
  source: ObservationSampleSource;
};

export type ObservationSampleInput = {
  device: string;
  value?: unknown;
  quality?: string;
  at: string;
  receivedAt?: string;
  clock?: string;
  sequence?: string;
  reason?: string;
};

export type ObservationSampleSource = {
  connection: string;
  revision: string;
  generation: string;
  sequence?: string;
  clock?: string;
};

export type ObservationSegment = {
  device: string;
  since: string;
  until: string;
};

export type ObservationStreamFrame = {
  kind: "snapshot" | "sample" | "gap";
  ref: AssetRef;
  object: AssetRef;
  record: string;
  device?: string;
  status: "ok" | "uncertain" | "gap" | "bad" | "stale" | "unbound";
  containment?: "inside" | "outside" | "uncertain";
  at: string;
  sample?: ObservationSample;
  reason?: string;
};

export type ObservationSubjectBinding = {
  object: AssetRef;
  subjectField: string;
  deviceField: string;
  validFromField: string;
  validUntilField?: string;
};

export type ObservationSummary = {
  from?: string;
  to?: string;
  requests: number;
  errors: number;
  warnings: number;
  averageMillis: number;
  maxMillis: number;
  sample: boolean;
  dropped: number;
};

export type ObservationUnknown = {
  since: string;
  until: string;
  reason: "coverage" | "gap" | "bad" | "uncertain" | "stale" | "late" | "rule";
};

export type ObservationVertex = {
  x: number;
  y: number;
};

export type OnboardingCatalogAnswer = {
  preselectedId?: string;
  packages: OnboardingPackageOption[];
};

export type OnboardingDependencyStep = {
  id: string;
  version: string;
  title: string;
  source: string;
  url?: string;
  sha256?: string;
};

export type OnboardingPackageOption = {
  id: string;
  version: string;
  title: string;
  description?: string;
  kind?: string;
  source: string;
  url?: string;
  sha256?: string;
  listing?: PackageListing;
  locales?: Record<string, CatalogLocale>;
};

export type OnboardingPackageReviewAnswer = {
  descriptor: PackageDescriptor;
  origin?: string;
  sha256?: string;
  dependencies: OnboardingDependencyStep[];
  applications: string[];
  roles: string[];
  problems?: string[];
};

export type OnboardingPackageReviewRequest = {
  id: string;
  version?: string;
  url?: string;
  sha256?: string;
  libraryUrl?: string;
};

export type OntologyField = {
  markings?: MarkingSet;
  knowledge?: boolean;
  aiInput?: boolean;
  sourceType?: "record" | "user-input" | "external-input" | "generated";
  property?: AssetBinding;
  valueType?: AssetBinding;
  format?: FormatRule[];
  name: string;
  title: string;
  group?: string;
  aside?: boolean;
  type: "text" | "longtext" | "integer" | "decimal" | "float" | "money" | "quantity" | "date" | "datetime" | "boolean" | "choice" | "reference" | "member" | "attachment";
  dimension?: string;
  unitRef?: string;
  choices?: string;
  ref?: string;
  refWhere?: FieldCondition[];
  refType?: string;
  stereotype?: string;
  stereotypes?: string[];
  inverse?: string;
  oneOf?: string;
  required?: boolean;
  search?: boolean;
  readOnly?: boolean;
  aliasOf?: string;
  when?: string;
  default?: string;
  live?: Expr;
  formulaExpr?: Expr;
  from?: Expr;
  formula?: string;
  read?: string[];
  write?: string[];
};

export type Operation = {
  rules?: RuleTablePlan;
  name: string;
  title: string;
  description: string;
  input: ValueSchema;
  output: ValueSchema;
  roles: string[];
  binding: OperationBinding;
  limits: OperationLimits;
};

export type OperationBinding = {
  kind: string;
  module?: string;
  abi?: string;
};

export type OperationLimits = {
  timeoutMillis: number;
  memoryPages: number;
  maxInputBytes: number;
  maxOutputBytes: number;
  stagedOutputBytes?: number;
  dataInputBytes?: number;
};

export type OperationRef = {
  app?: string;
  name: string;
  version: number;
};

export type OperationResult = {
  ownerVersion?: string;
  ref?: AssetRef;
  definition?: string;
  version?: number;
  module?: string;
  dependencies?: string;
  release?: string;
  id: string;
  state: string;
  output?: unknown;
  error?: string;
  generation: number;
  millis?: number;
};

export type OperationalAlert = {
  id: string;
  tenant: string;
  kind: string;
  severity: string;
  title: string;
  message: string;
  value: number;
  threshold: number;
  unit: string;
  openedAt: string;
};

export type OptionsRef = {
  set?: ModelRecordSet;
  rule?: ModelRule;
};

export type OrgSeed = {
  calendars?: Calendar[];
  structures: Structure[];
  units: Unit[];
  edges: Edge[];
  memberships: Membership[];
};

export type PackageAIRequirement = {
  problem?: string;
  ref: AssetRef;
  draftId?: string;
  model?: string;
  ready: boolean;
};

export type PackageApplication = {
  ref: AssetRef;
  title: string;
  draftId?: string;
  state?: string;
  published: boolean;
  pages: string[];
};

export type PackageBlueprint = {
  roots: AssetRef[];
  assets: ReleaseAsset[];
  guide?: string;
  setup?: PackageSetup;
  seed?: unknown[];
  migrations?: unknown[];
  views?: unknown[];
};

export type PackageCatalogEntry = {
  id: string;
  version: string;
  title: string;
  description?: string;
  url: string;
  sha256: string;
  listing?: PackageListing;
  kind?: string;
  locales?: Record<string, CatalogLocale>;
};

export type PackageConnection = {
  ref: AssetRef;
  title: string;
  draftId?: string;
  kind: string;
  credential: boolean;
  configured: boolean;
  ready: boolean;
};

export type PackageContractStatus = {
  contract: string;
  required: boolean;
  providers: string[];
  bound: boolean;
  provided?: boolean;
  consumers?: string[];
  entries?: string[];
};

export type PackageContracts = {
  requires?: string[];
  optional?: string[];
  provides?: string[];
};

export type PackageContribution = {
  view: string;
  surface?: string;
  title?: string;
  kind?: string;
  app?: string;
};

export type PackageDescriptor = {
  contracts?: PackageContracts;
  blueprint?: PackageBlueprint;
  id: string;
  version: string;
  minPlatformVersion?: string;
  title?: string;
  namespace: string;
  authorityDomain?: string;
  requires?: string[];
  capabilities?: CapabilityContract[];
  compatibility?: string;
  contributions?: PackageContribution[];
  artifactDigest?: string;
  description?: string;
  languages?: Record<string, Record<string, string>>;
};

export type PackageFieldChange = {
  name: string;
  change: string;
  before?: string;
  after?: string;
  incompatible?: boolean;
  migrated?: boolean;
  reason?: string;
};

export type PackageFieldChoiceImpact = {
  field: string;
  mappings: PackageValueMappingImpact[];
};

export type PackageFieldMigration = {
  field: string;
  expr: Expr;
};

export type PackageImpactConnection = {
  resource: AssetRef;
  configured: boolean;
  credential: boolean;
};

export type PackageImpactExtension = {
  project: string;
  packageId?: string;
  versionRange?: string;
  type: string;
  base: AssetBinding;
  targetVersion: string;
  fields: string[];
  issue?: string;
};

export type PackageImpactOutput = {
  resource: AssetRef;
  records: number;
  retained: boolean;
};

export type PackageImpactReference = {
  resource: AssetRef;
  consumer: AssetRef;
};

export type PackageInspectRequest = {
  url?: string;
  content?: unknown;
  contentBase64?: string;
  expectedSha256?: string;
};

export type PackageInstallPlan = {
  steps: PackageInstallStep[];
  problems?: string[];
};

export type PackageInstallStep = {
  id: string;
  version: string;
  title: string;
  action: string;
  status: string;
  installedVersion?: string;
  problem?: string;
};

export type PackageLibraryRefreshRequest = {
  id?: string;
};

export type PackageLibraryView = {
  id: string;
  url: string;
  resolvedUrl?: string;
  title?: string;
  builtin?: boolean;
  status: string;
  error?: string;
  fetchedAt?: string;
  entries: PackageCatalogEntry[];
};

export type PackageLifecycleImpact = {
  dependencies: string[];
  references: PackageImpactReference[];
  extensions: PackageImpactExtension[];
  runs: ApplicationRun[];
  connections: PackageImpactConnection[];
  outputs: PackageImpactOutput[];
};

export type PackageListing = {
  icon?: string;
  cover?: string;
  industries?: string[];
  domains?: string[];
  capabilities?: string[];
  keywords?: string[];
  stage?: string;
  source?: PackageListingSource;
};

export type PackageListingSource = {
  ecosystem: string;
  app: string;
  version?: string;
  license?: string;
  relation: string;
};

export type PackageMigration = {
  from: string;
  to?: string;
  title?: string;
  objects?: PackageObjectMigration[];
  work?: PackageWorkMigration[];
};

export type PackageMigrationPreview = {
  fromVersion: string;
  toVersion: string;
  steps: number;
  affectedRecords: number;
  inFlightWork: number;
  objects?: PackageObjectMigrationImpact[];
  work?: PackageWorkMigrationImpact[];
};

export type PackageMigrationState = {
  from: string;
  to: string;
  status: string;
  startedAt?: string;
  baseChange?: string;
  objectIndex?: number;
  cursor?: string;
  migrated?: number;
  workDone?: boolean;
  failedRecord?: string;
  problem?: string;
};

export type PackageObjectMigration = {
  object: string;
  renameFields?: Record<string, string>;
  fields?: PackageFieldMigration[];
  dropFields?: string[];
  states?: Record<string, string>;
  choices?: Record<string, Record<string, string>>;
};

export type PackageObjectMigrationImpact = {
  object: string;
  totalRecords: number;
  renameFields?: Record<string, string>;
  fields?: string[];
  dropFields?: string[];
  states?: PackageValueMappingImpact[];
  choices?: PackageFieldChoiceImpact[];
};

export type PackageOwnership = {
  id: string;
  version: string;
  project: string;
  name: string;
  title: string;
  createProject: boolean;
  entries: PackageOwnershipEntry[];
  problems: string[];
};

export type PackageOwnershipEntry = {
  id: string;
  project: string;
  managedBy: string;
  version: number;
  ref: AssetRef;
  from: string;
};

export type PackagePreparation = {
  contracts?: PackageContractStatus[];
  package: string;
  version: string;
  applications: PackageApplication[];
  connections: PackageConnection[];
  ai: PackageAIRequirement[];
  roles: PackageRoleRequirement[];
  setup?: PackageSetup;
  installed: boolean;
  installedVersion?: string;
  installationState?: string;
};

export type PackagePreview = {
  descriptor: PackageDescriptor;
  digest: string;
  artifactSha256?: string;
  origin: string;
  precheck: Precheck;
};

export type PackageReadiness = {
  ready: boolean;
  pending: number;
};

export type PackageRemoval = {
  id: string;
  ok: boolean;
  blockers: string[];
};

export type PackageRemovalImpact = {
  resource: AssetRef;
  consumer: AssetRef;
};

export type PackageResourceChange = {
  ref: AssetRef;
  change: string;
  before?: string;
  after?: string;
  fields?: PackageFieldChange[];
};

export type PackageReview = {
  id: string;
  version: string;
  changes: PackageResourceChange[];
  migrations?: PackageMigration[];
  migrationPreview?: PackageMigrationPreview;
  extensions: PackageImpactExtension[];
  removals: PackageRemovalImpact[];
  problems?: string[];
  impact: PackageLifecycleImpact;
};

export type PackageRoleRequirement = {
  app: string;
  role: string;
  held: boolean;
  available: boolean;
};

export type PackageSetup = {
  roles: PackageSetupRole[];
  steps: PackageSetupStep[];
};

export type PackageSetupRole = {
  app: string;
  role: string;
};

export type PackageSetupStep = {
  name: string;
  app: string;
  schema: string;
  target: EntityRef;
  payload: string;
};

export type PackageValueMappingImpact = {
  from: string;
  to: string;
  records: number;
};

export type PackageView = {
  plan: PackageInstallPlan;
  update?: boolean;
  downgrade?: boolean;
  rollback?: boolean;
  origin?: string;
  product?: string;
  candidate?: string;
  sourceDigest?: string;
  removal?: PackageRemoval;
  descriptor: PackageDescriptor;
  installed?: InstalledPackage;
  precheck: Precheck;
  source: string;
  space?: string;
  kind?: string;
};

export type PackageWorkMigration = {
  kind: string;
  from: string;
  policy: string;
  to?: string;
  reason?: string;
};

export type PackageWorkMigrationImpact = {
  kind: string;
  from: string;
  policy: string;
  to?: string;
  reason?: string;
  inFlight: number;
};

export type Page = {
  format: number;
  name: string;
  title: string;
  description?: string;
  object: AssetRef;
  dataBindings: PageDataBinding[];
  actionTriggers: PageActionTrigger[];
  inputSchema: PageInputSchema;
  scopeVisibility: PageScopeVisibility;
  widgetSpec: PageWidgetSpec;
  presentationWords?: Record<string, string>;
};

export type PageActionEffect = {
  ref: AssetRef;
  recordVariable?: string;
  inputs?: Record<string, PageValue>;
};

export type PageActionParameter = {
  parameter: string;
  field: string;
};

export type PageActionTrigger = {
  id: string;
  owner?: string;
  binding: string;
  actions?: AssetRef[];
  function?: AssetBinding;
  operation?: AssetBinding;
  inputs?: Record<string, Binding>;
  defaults?: PageActionParameter[];
  inlineEdit?: PageInlineEdit;
  events?: PageEventBinding[];
};

export type PageCollectionInput = {
  kind: string;
  object: AssetRef;
  predicate: RecordSetPredicate;
  sort: string[];
  sortLocked?: boolean;
  traversal?: LinkTraversal;
  bindings?: AssetBinding[];
};

export type PageCompositeResult = {
  sources: Record<string, PageCompositeSource>;
  cells?: PageMatrixCell[];
};

export type PageCompositeSource = {
  object: string;
  records: Record<string, unknown>[];
};

export type PageComputeResource = {
  operation: AssetBinding;
  recordVariable: string;
  inputs: Record<string, Binding>;
  outputField?: string;
};

export type PageDataBinding = {
  value?: Expr;
  acyclic?: boolean;
  id: string;
  owner?: string;
  kind: string;
  object: AssetRef;
  model?: ModelBinding;
  models?: Record<string, ModelViewBinding>;
  fields?: FieldRef[];
  fieldSlots?: Record<string, FieldRef[]>;
  ports?: Record<string, string>;
  query?: AssetBinding;
  resources?: PageResourceBinding[];
  limit?: number;
};

export type PageEffect = {
  kind: string;
  target?: string;
  value?: unknown;
  from?: string;
  action?: PageActionEffect;
  navigate?: PageNavigation;
};

export type PageEventBinding = {
  control?: string;
  source: string;
  event: string;
  effects: PageEffect[];
};

export type PageInlineEdit = {
  action: AssetRef;
  fields: string[];
};

export type PageInputSchema = {
  variables?: Record<string, PageVariable>;
  queries?: Record<string, PageQuery>;
  interface?: PageInterface;
  selections?: SelectionVariable[];
};

export type PageInterface = {
  version: number;
  inputs?: Record<string, PagePort>;
  outputs?: Record<string, PagePort>;
};

export type PageMatrixCell = {
  row: string;
  column: string;
  value: unknown;
  kind: string;
};

export type PageModelRead = {
  page: AssetRef;
  contentVersion?: string;
  query?: Query;
  draft?: Page;
  section: string;
  records?: Record<string, PageModelRecord>;
  values?: Record<string, unknown>;
  offset?: number;
  limit?: number;
  search?: string;
  sort?: string[];
};

export type PageModelRecord = {
  object: string;
  id: string;
};

export type PageModelResult = {
  composite?: PageCompositeResult;
  object: string;
  records: Record<string, unknown>[];
  total: number;
  partial: boolean;
  hidden: boolean;
  fields: FieldInfo[];
  access: Record<string, Record<string, Verdict>>;
  authorization?: AuthzCollection;
  model: ModelBinding;
  labelField?: string;
  sort?: string[];
  sortLocked?: boolean;
};

export type PageModelRule = {
  action: AssetRef;
  title: string;
  criteria: RuleCriteria;
};

export type PageNavigation = {
  page: AssetRef;
  interfaceVersion: number;
  inputs?: Record<string, PageValue>;
  results?: Record<string, string>;
};

export type PagePort = {
  variable: string;
  type: string;
  object?: AssetRef;
  required?: boolean;
};

export type PageQuery = {
  input?: string;
  direction?: string;
  itemOwner?: string;
  set?: PageQuerySet;
  owner?: string;
  title?: string;
  object: AssetRef;
  interface?: string;
  query?: AssetBinding;
  filter?: Expr;
  search?: PageValue;
  for?: PageValue;
  sort?: string[];
  limit: number;
  offset?: number;
};

export type PageQuerySet = {
  op: string;
  inputs: string[];
};

export type PageRequest = {
  app: string;
  owner?: string;
  page: string;
};

export type PageResourceBinding = {
  readOnly?: boolean;
  id: string;
  kind: string;
  asset?: AssetBinding;
  object?: AssetRef;
  url?: string;
  origin?: string;
  contentVersion?: string;
  interfaceVersion?: number;
  inputs?: Record<string, PageValue>;
  outputs?: Record<string, string>;
  fields?: FieldRef[];
  source?: string;
  limit?: number;
};

export type PageResourceSource = {
  compute?: PageComputeResource;
  port?: string;
  measure?: string;
  field?: string;
  fields?: string[];
  object?: AssetRef;
  query?: string;
  variable?: string;
  kind: string;
  section?: string;
  node?: string;
};

export type PageScope = {
  id: string;
  parent?: string;
  kind: string;
  binding?: string;
  bindings?: Record<string, string>;
  maxIterations?: number;
  inactive?: boolean;
};

export type PageScopeVisibility = {
  scopes: PageScope[];
  owners: Record<string, string>;
  root: string;
};

export type PageValue = {
  variable?: string;
  literal?: unknown;
};

export type PageVariable = {
  ruleType?: Type;
  rule?: Expr;
  writable?: boolean;
  title?: string;
  scope: string;
  owner?: string;
  type: string;
  mode: string;
  initial?: unknown;
  source?: PageResourceSource;
};

export type PageView = {
  application: ApplicationView;
  page: Page;
  entity?: EntityInfo;
  actions: Action[];
};

export type PageWidgetSpec = {
  format: string;
  body: unknown;
};

export type Pair = {
  source: string;
  target: string;
};

export type Passage = {
  document: string;
  title: string;
  chunk: number;
  text: string;
  score: number;
};

export type PathChange = {
  path: string;
  op: "add" | "remove" | "replace";
  before?: unknown;
  after?: unknown;
};

export type PathConflict = {
  path: string;
  base?: unknown;
  main?: unknown;
  branch?: unknown;
};

export type PendingWorkspace = {
  id: string;
  name?: string;
  expires: string;
};

export type Period = {
  from?: string;
  until?: string;
};

export type PermissionAction = {
  id: string;
  title: string;
  scope: string;
};

export type PersonalRead = {
  id?: string;
  at: string;
  member: string;
  type: string;
  ids: string[];
  fields: string[];
};

export type PersonalReadCoverage = {
  retainedFrom?: string;
  filtered?: boolean;
  truncated?: boolean;
};

export type PersonalReadPage = {
  entries: PersonalRead[];
  nextCursor?: string;
  hasMore: boolean;
  coverage: PersonalReadCoverage;
};

export type Pin = {
  ref: string;
  label?: string;
  anchor: string;
  at: number[];
};

export type Pipeline = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  input: string;
  steps: TransformStep[];
  expectations?: TransformExpectation[];
  outputDataset?: string;
  outputObject?: string;
  key?: string;
  compartments?: string[];
  marking?: string;
  outputEnterprise?: EnterpriseTarget;
  every?: string;
  state: string;
  runner?: string;
  runnerScopes?: string;
  requested?: boolean;
  last?: PipelineRun;
  definitionVersion?: number;
  published?: string;
  definitionVersions?: string[];
};

export type PipelinePreview = {
  inputVersion: number;
  inputRows: number;
  sampledRows: number;
  truncated: boolean;
  rows: Record<string, unknown>[];
  quarantine: QuarantinedRow[];
  marking?: string;
  compartments?: string[];
};

export type PipelinePreviewRequest = {
  pipeline: Pipeline;
};

export type PipelineRun = {
  execution?: IntegrationExecution;
  definitionVersion?: string;
  at: string;
  inputVersion: number;
  rows: number;
  written: number;
  deleted?: number;
  object?: string;
  marking?: string;
  compartments?: string[];
  declassified?: string[];
  merged?: number;
  quarantined: number;
  failed: number;
  error?: string;
  quarantine?: QuarantinedRow[];
  failures?: SourceFailure[];
  outputVersion?: number;
};

export type PipelineSchedule = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  pipeline: string;
  every: string;
  enabled: boolean;
  lastRun?: string;
  runner?: string;
  runnerScopes?: string;
  definitionVersion?: number;
  published?: string;
  definitionVersions?: string[];
  lastBuild?: string;
  nextDue?: string;
};

export type PolicyRecord = {
  id: string;
  title: string;
  effect: string;
  permission: string;
  where?: Record<string, string>;
  from?: string;
  until?: string;
};

export type PollOptionView = {
  id: string;
  label: string;
  count: number;
  voters?: string[];
};

export type PollView = {
  id: string;
  channel: string;
  messageId: string;
  question: string;
  options: PollOptionView[];
  maxChoices: number;
  anonymous?: boolean;
  closesAt?: string;
  closed?: boolean;
  totalVotes: number;
  myVotes?: string[];
};

export type Precheck = {
  id: string;
  version: string;
  ok: boolean;
  problems?: string[];
  missing?: string[];
  bindings?: CapabilityBinding[];
};

export type Process = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  kind?: "flow" | "automation";
  object?: string;
  trigger?: Expr;
  repeat?: boolean;
  when?: string;
  manual?: boolean;
  every?: string;
  scheduler?: string;
  input?: unknown;
  inputSchema?: ValueSchema;
  continuous?: Continuous;
  steps: ProcessStep[];
  lanes?: ProcessLane[];
  layout?: Record<string, NodePosition>;
  pauseReason?: string;
  paused?: boolean;
  state: "draft" | "published";
  version?: number;
  published?: string;
  versions?: string[];
};

export type ProcessDiagnostic = {
  node?: string;
  code: string;
  message: string;
};

export type ProcessDiagnostics = {
  valid: boolean;
  issues: ProcessDiagnostic[];
};

export type ProcessLane = {
  name: string;
  title?: string;
};

export type ProcessStep = {
  name: string;
  title?: string;
  notify?: NotificationEffect;
  message?: MessageEffect;
  kind: "payload" | "query" | "notify" | "post_message" | "action" | "transform" | "branch" | "switch" | "foreach" | "while" | "fork" | "join" | "ask" | "wait" | "subflow" | "ai" | "compute" | "end" | "fail" | "break" | "continue";
  lane?: string;
  inputs?: Record<string, Binding>;
  balance?: Record<string, BalanceRule>;
  value?: Binding;
  target?: Binding;
  condition?: Expr;
  collection?: Binding;
  waitUntil?: Binding;
  cases?: Record<string, string>;
  branches?: string[];
  next?: string;
  error?: string;
  ask?: string;
  answers?: string[];
  act?: string;
  protocol?: string;
  app?: string;
  query?: string;
  queryVersion?: number;
  function?: FunctionRef;
  operation?: OperationRef;
  body?: string;
  maxIterations?: number;
  concurrency?: number;
  mode?: "all" | "any";
  timeoutSeconds?: number;
  untilSeconds?: number;
  retryAttempts?: number;
  retryBackoffMs?: number;
  flow?: string;
  flowVersion?: number;
};

export type Profile = {
  member: string;
  displayName?: string;
  givenName?: string;
  familyName?: string;
  title?: string;
  pronouns?: string;
  email?: string;
  phone?: string;
  avatar?: string;
  language?: string;
  timezone?: string;
  dateFormat?: string;
  numberFormat?: string;
  weekStart?: string;
  inApp?: boolean;
  mail?: boolean;
  digest?: string;
  quietFrom?: string;
  quietTo?: string;
  statusText?: string;
  statusTone?: string;
  statusUntil?: string;
  homePage?: string;
  theme?: string;
  styleTheme?: string;
  accentTone?: string;
  density?: string;
  railExpanded?: boolean;
  sidebarCollapsed?: boolean;
  sidebarWidth?: number;
  lastSeen?: string;
};

export type ProfileEntry = {
  stereotype: string;
  title: string;
  plural: string;
  kinds?: string[];
  icon?: string;
};

export type ProjectAccessView = {
  approvals: number;
  members: ProjectMember[];
  manage: boolean;
  people?: ProjectPerson[];
};

export type ProjectMember = {
  member: string;
  role?: string;
  until?: string;
};

export type ProjectPerson = {
  id: string;
  name: string;
  avatar?: string;
};

export type ProjectSummary = {
  id: string;
  title: string;
};

export type PromotionResult = {
  from: string;
  to: string;
  candidate: string;
  digest: string;
  active: boolean;
  key: string;
  assets: number;
};

export type PromotionTarget = {
  tenant: string;
  member: string;
  at: string;
  active: boolean;
};

export type PropertyType = {
  name: string;
  title: string;
  description: string;
  type: string;
};

export type ProposalAdoption = {
  function: FunctionRef;
  input: string;
  mapping: ProposalInput[];
};

export type ProposalInput = {
  output: string;
  input: string;
};

export type ProposalPolicy = {
  handoffRole?: string;
  confidenceField?: string;
  minimumConfidence?: number;
  expiresAfterSeconds: number;
};

export type ProposedAction = {
  schema: string;
  type: string;
  id: string;
  payload: string;
  revision: number;
  operation?: string;
  typeTitle?: string;
  actionTitle?: string;
  targetTitle?: string;
  currentRevision?: number;
  conflict?: string;
  before?: Record<string, unknown>;
  after?: Record<string, unknown>;
  refs?: Record<string, Record<string, string>>;
};

export type Protocol = {
  Name: string;
  Version: number;
  Actions: Action[];
  Reads: string[];
  readSchemas?: Record<string, Field[]>;
  Events: ProtocolEvent[];
};

export type ProtocolCall = {
  target: string;
  idempotencyKey: string;
  payload: unknown;
};

export type ProtocolEvent = {
  name: string;
  title: string;
};

export type ProtocolInfo = {
  contract?: Protocol;
  id: string;
  title?: string;
  description?: string;
  declared?: boolean;
  actions: string[];
  reads: string[];
  events: ProtocolEvent[];
  providers: string[];
  consumers: string[];
  bound?: string;
  implementations?: ImplementationInfo[];
};

export type ProtocolReleaseDescriptor = {
  name: string;
  version: number;
  actions: Action[];
  reads: string[];
  actionBindings?: Record<string, AssetRef>;
  actionRoles?: Record<string, string[]>;
  readBindings?: Record<string, AssetRef>;
};

export type ProvidedCapability = {
  ref: AssetRef;
  version: string;
  capability: Capability;
};

export type Provider = {
  id: string;
  kind: string;
  vendor?: string;
  baseUrl: string;
  secret?: string;
  wire: string;
};

export type PublicPortalArticleView = {
  tenantId: string;
  id: string;
  spaceId: string;
  spaceSlug: string;
  spaceTitle: string;
  slug: string;
  title: string;
  summary?: string;
  body: string;
  refDeclaration?: string;
  verifiedBy?: string;
  readingMinutes?: number;
  pdfUrl?: string;
  updatedAt: string;
};

export type PublicPortalDocSpaceView = {
  id: string;
  slug: string;
  title: string;
  description?: string;
  sortOrder?: number;
  articles: PublicPortalDocTreeItem[];
};

export type PublicPortalDocTreeItem = {
  id: string;
  spaceSlug: string;
  slug: string;
  title: string;
  summary?: string;
  parentId?: string;
  sortOrder?: number;
  children?: PublicPortalDocTreeItem[];
};

export type PublicPortalDocsIndexView = {
  tenantId: string;
  siteId: string;
  spaces: PublicPortalDocSpaceView[];
  updatedAt: string;
};

export type PublicPortalInquiryAnswer = {
  id: string;
  state: string;
  createdAt: string;
  downstreamRef?: string;
  downstreamRefType?: string;
};

export type PublicPortalInquiryInput = {
  pageSlug?: string;
  name: string;
  email: string;
  phone?: string;
  company?: string;
  role?: string;
  message?: string;
  source?: string;
  utmSource?: string;
  utmMedium?: string;
  utmCampaign?: string;
};

export type PublicPortalMediaRef = {
  assetId?: string;
  track?: string;
  alt?: string;
  caption?: string;
  url?: string;
  lightUrl?: string;
  darkUrl?: string;
  lightZhUrl?: string;
  darkZhUrl?: string;
  lightEnUrl?: string;
  darkEnUrl?: string;
};

export type PublicPortalNavItem = {
  label: string;
  href: string;
  kind?: string;
};

export type PublicPortalPageView = {
  tenantId: string;
  siteId: string;
  pageId: string;
  slug: string;
  title: string;
  summary?: string;
  seoTitle?: string;
  seoDescription?: string;
  canonicalPath: string;
  ogImageUrl?: string;
  heroAsset?: PublicPortalMediaRef;
  ctaPrimaryLabel?: string;
  ctaPrimaryHref?: string;
  ctaSecondaryLabel?: string;
  ctaSecondaryHref?: string;
  sections: PublicPortalSectionView[];
  updatedAt: string;
};

export type PublicPortalSearchAnswer = {
  query: string;
  hits: PublicPortalSearchHit[];
};

export type PublicPortalSearchHit = {
  kind: string;
  document: string;
  title: string;
  summary?: string;
  snippet?: string;
  href: string;
  spaceSlug?: string;
  score: number;
};

export type PublicPortalSectionItem = {
  id?: string;
  rowPosition?: number;
  itemKind?: string;
  title: string;
  description?: string;
  badge?: string;
  value?: string;
  col2?: string;
  col3?: string;
  tone?: string;
  code?: string;
  language?: string;
  href?: string;
  author?: string;
  role?: string;
  verifiedBy?: string;
  sourceRef?: string;
  updatedAt?: string;
  media?: PublicPortalMediaRef;
};

export type PublicPortalSectionView = {
  id: string;
  rowPosition: number;
  kind: string;
  eyebrow?: string;
  title?: string;
  body?: string;
  ctaPrimaryLabel?: string;
  ctaPrimaryHref?: string;
  ctaSecondaryLabel?: string;
  ctaSecondaryHref?: string;
  code?: string;
  codeLanguage?: string;
  codeTitle?: string;
  matrixHeaders?: string[];
  verifiedBy?: string;
  sourceRef?: string;
  media?: PublicPortalMediaRef;
  items?: PublicPortalSectionItem[];
  sandboxType?: string;
  sandboxColumns?: string[];
  sandboxRows?: Record<string, unknown>[];
};

export type PublicPortalSiteView = {
  tenantId: string;
  siteId: string;
  hostDomain?: string;
  title: string;
  tagline?: string;
  announcement?: string;
  announcementUrl?: string;
  defaultPage?: string;
  defaultDocSpace?: string;
  webchatEnabled?: boolean;
  signupBundle?: string;
  navItems: PublicPortalNavItem[];
  language?: string;
  languages?: string[];
  telemetry?: PublicPortalTelemetry;
  updatedAt: string;
};

export type PublicPortalTelemetry = {
  schemaEpoch: number;
  publishedTypes: number;
  publishedPages: number;
  publicArticles: number;
  updatedAt: string;
};

export type QuarantinedRow = {
  reason: string;
  row: Record<string, unknown>;
};

export type Query = {
  businessTime?: BusinessTime;
  traversal?: LinkTraversal;
  set?: QuerySet;
  domain?: unknown;
  filter?: Expr;
  parameters?: Record<string, Value>;
  search?: string;
  sort?: string[];
  offset?: number;
  limit?: number;
  archived?: boolean;
};

export type QuerySet = {
  op: string;
  inputs: RecordSetPredicate[];
};

export type QueueHealth = {
  app: string;
  depth: number;
  oldestSeconds: number;
};

export type QuotaPlan = {
  id: string;
  title: string;
  description?: string;
  quota: TenantQuota;
};

export type QuotaRequest = {
  plan?: string;
  quota?: TenantQuota;
  reason?: string;
};

export type QuotaThresholds = {
  soft?: number;
  hard?: number;
};

export type RecordAction = {
  schema: string;
  allowed: boolean;
  reason?: string;
  inputs?: Record<string, unknown>;
};

export type RecordChange = {
  change: string;
  schema: string;
  by: string;
  at: string;
  fields: FieldChange[];
};

export type RecordDelivery = {
  id: string;
  event: string;
  state: string;
  at: string;
  message?: string;
  receipt?: string;
};

export type RecordFieldProvenance = {
  kind: string;
  connector?: string;
  sourceTime?: string;
  at?: string;
  by?: string;
};

export type RecordPage = {
  liveRestricted?: Record<string, string[]>;
  actions?: Record<string, RecordAction[]>;
  refs?: Record<string, Record<string, string>>;
  records: unknown[];
  total: number;
  partial?: boolean;
  formats?: Record<string, Record<string, FieldFormat>>;
};

export type RecordProvenance = {
  fields: Record<string, RecordFieldProvenance>;
};

export type RecordSectionView = {
  section: string;
  partial?: boolean;
  history?: RecordChange[];
  ai?: Record<string, AICaller>;
  refs?: Record<string, Record<string, string>>;
  people?: Record<string, string>;
  related?: Related[];
  processes?: unknown[];
  approvals?: unknown[];
  tasks?: unknown[];
  files?: unknown[];
  comments?: unknown[];
  mentions?: MentionEntry[];
  following?: boolean;
  linked?: Related[];
  activity?: unknown[];
  deliveries?: RecordDelivery[];
};

export type RecordSet = {
  businessTime?: BusinessTime;
  name: string;
  from: string;
  binding?: AssetBinding;
  direction?: string;
  object: string;
  path?: string[];
  where?: Expr[];
  order: RecordSetSort[];
  limit: number;
};

export type RecordSetPredicate = {
  domain?: unknown;
  filter?: Expr;
  parameters?: Record<string, Value>;
  search?: string;
  set?: QuerySet;
};

export type RecordSetRef = {
  object: string;
  id: string;
  name: string;
};

export type RecordSetResult = {
  authorization?: AuthzCollection;
  object: string;
  records: unknown[];
  partial: boolean;
  sources?: string[];
  definition: string;
  refs?: Record<string, Record<string, string>>;
  total?: number;
  sums?: Record<string, unknown>;
  sumErrors?: Record<string, string>;
};

export type RecordSetSort = {
  expr: Expr;
  desc?: boolean;
};

export type RecordVersionPin = {
  reference: string;
  versionField: string;
  source: string;
  version: unknown;
  at: string;
};

export type RecordView = {
  changes?: ObjectChange[];
  partial?: boolean;
  actions?: RecordAction[];
  refs?: Record<string, Record<string, string>>;
  people?: Record<string, string>;
  effective?: boolean;
  values?: Record<string, unknown>;
  formats?: Record<string, FieldFormat>;
  valueErrors?: Record<string, string>;
  restricted?: string[];
  restrictedFields?: RestrictedField[];
  record: unknown;
  history?: RecordChange[];
  ai?: Record<string, AICaller>;
  related?: Related[];
  processes?: unknown[];
  approvals?: unknown[];
  tasks?: unknown[];
  files?: unknown[];
  comments?: unknown[];
  following?: boolean;
  linked?: Related[];
  activity?: unknown[];
  deliveries?: RecordDelivery[];
};

export type RecordsAggregate = {
  partial?: boolean;
  window?: AggregateWindowResult;
  histogram?: HistogramResult;
  columns: Column[];
  rows: Record<string, unknown>[];
};

export type RecoverableWorkspace = {
  id: string;
  name?: string;
  deletedAt: string;
  graceUntil: string;
};

export type Refusal = {
  when: Expr;
  level: string;
  code: string;
  message: string;
  translations?: Record<string, string>;
  route?: TxnRef;
  record?: TxnStep;
  escalation?: RefusalEscalation;
};

export type RefusalCodeCount = {
  category: string;
  code: string;
  type: string;
  count: number;
};

export type RefusalEscalation = {
  count: number;
  windowSeconds: number;
  reviewerRole: string;
};

export type Related = {
  type: string;
  field: string;
  relation?: string;
  title: string;
  records: unknown[];
  total: number;
};

export type RelationMigrationPlan = {
  binding: AssetBinding;
  links: Link[];
  partial: boolean;
  migrated: boolean;
};

export type Relationship = {
  id: string;
  stereotype: string;
  kind?: string;
  source: string;
  target: string;
  role?: string;
  relation?: string;
  share?: number;
  primary?: boolean;
  from?: string;
  until?: string;
  periods?: Period[];
};

export type ReleaseActivateRequest = {
  candidateId: string;
  key: string;
  upgradeId?: string;
};

export type ReleaseActive = {
  id: string;
};

export type ReleaseAsset = {
  ref: AssetRef;
  contractVersion: number;
  sourceVersion: string;
  requires: AssetRef[];
  provides?: Capability[];
  body: unknown;
};

export type ReleaseDraftClosure = {
  drafts: JointDraftRef[];
};

export type ReleaseDraftResource = {
  ref: AssetRef;
  title: string;
};

export type ReleaseDraftRestore = {
  type: string;
  action: string;
  payload: unknown;
};

export type ReleaseDraftReview = {
  kind: string;
  id: string;
  checked: boolean;
  issues: string[];
  change?: DraftChange;
  downstream: ReleaseDraftResource[];
};

export type ReleaseDraftsRequest = {
  kind: string;
  id: string;
  branch?: string;
};

export type ReleaseEvaluationRequest = {
  candidateId: string;
  planId?: string;
  agent?: string;
  key: string;
};

export type ReleaseEvaluationStarted = {
  id: string;
};

export type ReleaseFieldAddition = {
  type: string;
  field: string;
  kind: string;
  records: number;
  sourceShape: string;
};

export type ReleasePage = {
  candidates: ReleaseSummary[];
  total: number;
  activeId: string;
};

export type ReleasePreview = {
  currentId?: string;
  candidateId?: string;
  included: AssetRef[];
  added: AssetRef[];
  removed: AssetRef[];
  changed: AssetRef[];
  diagnostic?: string;
  drafts?: JointDraftRef[];
  draftReviews?: ReleaseDraftReview[];
  candidateActions: Action[];
};

export type ReleasePreviewRequest = {
  drafts: JointDraftRef[];
  branch?: string;
};

export type ReleaseSaveRequest = {
  kind?: string;
  id?: string;
  drafts?: JointDraftRef[];
  candidateId: string;
  key: string;
};

export type ReleaseSaved = {
  id: string;
};

export type ReleaseSummary = {
  id: string;
  title: string;
  assets: number;
  from?: string;
  promotedAt?: string;
  promotedTo?: PromotionTarget[];
};

export type ReleaseUpgradePlan = {
  id: string;
  candidateId: string;
  activeId: string;
  additions: ReleaseFieldAddition[];
};

export type ReleaseWorkingDraft = {
  kind: string;
  id: string;
  type: string;
  title: string;
};

export type ReleaseWorkingState = {
  drafts: ReleaseWorkingDraft[];
};

export type ResourceDirectory = {
  resources: ResourceEntry[];
  folders: Folder[];
};

export type ResourceEntry = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  ref: AssetRef;
  type?: string;
  draft?: string;
  variant?: string;
  title: string;
  project: string;
  folder?: string;
  version: number;
  state: string;
  managedBy?: string;
  path: string[];
  canOpen: boolean;
  canEdit: boolean;
};

export type RestrictedField = {
  name?: string;
  title?: string;
  group?: string;
  aside?: boolean;
  position?: number;
};

export type Result = {
  sources?: string[];
  value: Value;
  reasons?: Issue[];
};

export type RetainedArtifact = {
  version: string;
  digest?: string;
  at: string;
};

export type RetainedRecordLink = {
  object: string;
};

export type RolePermissions = {
  role: string;
  title?: string;
  holders: number;
  actions: PermissionAction[];
};

export type RuleCollection = {
  set?: string;
  protocol?: string;
  fields?: FieldInfo[];
  app: string;
  query: string;
  version: number;
  object: string;
  of?: string;
  policy: string;
};

export type RuleCriteria = {
  reads: RuleReadSpec;
  conditions: RuleCriterion[];
};

export type RuleCriterion = {
  expr: Expr;
  message: string;
};

export type RuleReadSpec = {
  priorBalance?: boolean;
  object?: string;
  inputs?: Record<string, Type>;
  collections?: Record<string, RuleCollection>;
};

export type RuleTablePlan = {
  reads: RuleReadSpec;
  rows: RuleTableRow[];
  default?: unknown;
};

export type RuleTableRow = {
  condition: Expr;
  result: unknown;
};

export type RunStep = {
  at: string;
  tool: string;
  arguments?: string;
  rationale?: string;
  outcome: string;
  tokens?: number;
  calls?: ToolCall[];
  callId?: string;
  content?: string;
  sources?: string[];
};

export type Said = {
  text: string;
  origin?: string;
  conflict?: boolean;
};

export type SampleRecords = {
  type: string;
  records: unknown[];
};

export type SampleSet = {
  name: string;
  title: string;
  samples: SampleRecords[];
};

export type SavedReleaseReview = {
  ai?: ApplicationAI[];
  preview: ReleasePreview;
  assets: ReleaseAsset[];
  active: boolean;
  runningMatches: boolean;
  runningDiagnostic?: string;
  canActivate: boolean;
  activationDiagnostic?: string;
  upgradePlan?: ReleaseUpgradePlan;
  extensions?: PackageImpactExtension[];
  from?: string;
  promotedAt?: string;
  promotedTo?: PromotionTarget[];
};

export type SavedView = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  share?: "self" | "project" | "tenant";
  project?: string;
  title: string;
  entity: string;
  state: string;
  owner: string;
};

export type Schedule = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  pipeline: string;
  every: string;
  enabled: boolean;
  lastRun?: string;
  runner?: string;
  runnerScopes?: string;
  definitionVersion?: number;
  published?: string;
  definitionVersions?: string[];
};

export type ScheduledMessageView = {
  id: string;
  channel: string;
  body?: string;
  refs?: string[];
  attachments?: MessageAttachment[];
  sendAt: string;
};

export type SchemaVersion = {
  version: string;
  family: number;
};

export type SearchAround = {
  from: ObjectSet;
  link: AssetBinding;
  direction: string;
};

export type SelectionVariable = {
  name: string;
  object: AssetRef;
};

export type Sequence = {
  Name: string;
  Pattern: string;
  Yearly: boolean;
  SeedRecord?: string;
  SeedField?: string;
};

export type Session = {
  id: string;
  kind: string;
  token?: string;
  agent?: string;
  first: string;
  last: string;
  current: boolean;
  ended?: string;
};

export type SettingValue = {
  name: string;
  title: string;
  description: string;
  type: "boolean" | "integer" | "text" | "choice";
  default: string;
  choices?: string[];
  value: string;
};

export type SignIn = {
  registrationUrl?: string;
  issuer?: string;
  client?: string;
  localAuth?: boolean;
  identities?: Identity[];
};

export type Signal = {
  at: string;
  kind: string;
  by: string;
  detail?: string;
  value?: string;
};

export type SimulatedChange = {
  before?: unknown;
  type: string;
  id: string;
  record: unknown;
};

export type SimulatedFlow = {
  id: string;
  flow: string;
  version: number;
  dependencies?: string;
  release?: string;
  state: string;
  tokens: Token[];
  trace: TraceLine[];
  outputs?: Record<string, unknown>;
};

export type Simulation = {
  issues?: FieldIssue[];
  refusalCode?: string;
  unsupported?: boolean;
  traceTruncated?: boolean;
  input?: SimulationStep;
  trace?: DecisionTrace[];
  read?: unknown;
  rolledBack?: boolean;
  accepted: boolean;
  refusal?: string;
  changes: SimulatedChange[];
  matched?: boolean;
  flows?: SimulatedFlow[];
  tasks?: WorkTask[];
  functions?: FunctionRun[];
  computeMatched?: boolean;
  functionMatched?: boolean;
};

export type SimulationActor = {
  member: string;
  steps: Simulation[];
  testId: string;
  recovered: boolean;
  passed?: boolean;
};

export type SimulationSample = {
  type: string;
  records: unknown[];
};

export type SimulationStep = {
  read?: boolean;
  type: string;
  id: string;
  action: string;
  payload: unknown;
  expect?: string;
  as?: string;
  advanceSeconds?: number;
  flow?: string;
  step?: string;
  answer?: string;
  function?: FunctionFixture;
  compute?: ComputeFixture;
};

export type Source = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  connection?: string;
  profile?: "json" | "csv" | "odata" | "table";
  url?: string;
  entity?: string;
  filter?: string;
  since?: string;
  cursor?: string;
  allowPrivate?: boolean;
  header?: string;
  path?: string;
  dataset?: string;
  object?: string;
  key?: string;
  mapping?: SourceField[];
  stream?: boolean;
  every?: string;
  state: string;
  publisher?: string;
  publisherScopes?: string;
  puller?: string;
  pullerScopes?: string;
  requested?: boolean;
  last?: SourcePull;
  definitionVersion?: number;
  published?: string;
  definitionVersions?: string[];
};

export type SourceFailure = {
  id: string;
  outcome: string;
};

export type SourceField = {
  from: string;
  to: string;
  convert?: string;
};

export type SourcePreview = {
  rows: Record<string, unknown>[];
};

export type SourcePull = {
  execution?: IntegrationExecution;
  definitionVersion?: string;
  object?: string;
  marking?: string;
  compartments?: string[];
  at: string;
  rows: number;
  applied: number;
  created?: number;
  updated?: number;
  deleted?: number;
  failed: number;
  merged?: number;
  error?: string;
  failures?: SourceFailure[];
  cursor?: string;
};

export type SpeakRequest = {
  model?: string;
  input: string;
  voice?: string;
  responseFormat?: string;
  speed?: number;
  sampleRate?: number;
};

export type Stamp = {
  by?: string;
  at?: string;
  change?: string;
};

export type State = {
  name: string;
  title: string;
  tone?: "info" | "success" | "warning" | "danger" | "neutral";
  description?: string;
};

export type StreamAggregate = {
  node: string;
  kernel?: string;
  above?: number;
  signal?: string;
  group?: string[];
  measures: string[];
};

export type StreamIntake = {
  sourceRecord: string;
  key: string;
  partition: string[];
  eventTime: string;
  value: string;
  offset?: "latest" | "earliest";
  fields?: string[];
  retry?: StreamPreparationRetry;
};

export type StreamOutput = {
  node: string;
  name: string;
  mode: string;
};

export type StreamPreparationRetry = {
  attempts: number;
  backoffMs: number;
};

export type StreamThreshold = {
  node: string;
  field: string;
  high: number;
  low: number;
  debounceMs: number;
  severity?: string;
};

export type StreamWindow = {
  node: string;
  windowMs: number;
  slideMs: number;
  watermarkMs: number;
  maxRecords: number;
  retry?: StreamPreparationRetry;
  lateEvents: string;
};

export type Structure = {
  id: string;
  name: string;
  kind: string;
  matrix?: boolean;
};

export type Submission = Record<string, unknown>;

export type SubmissionAnswer = {
  record?: ChangeRecord;
  error?: ErrorBody;
};

export type SupportAnswer = {
  read: string;
  answer?: unknown;
  error?: string;
};

export type SupportGrant = {
  id: string;
  tenant: string;
  member: string;
  reason: string;
  opened: string;
  expires: string;
  uses: number;
};

export type SupportRead = {
  tenant: string;
  grant: string;
  at: string;
  health: TenantHealth;
  audit: AuditEntry[];
  answers?: SupportAnswer[];
};

export type Table = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  name: string;
  title: string;
  description?: string;
  reads?: RuleReadSpec;
  inputs: TableColumn[];
  outputs: TableColumn[];
  proposal?: boolean;
  rows: TableRow[];
  default?: string[];
  state: string;
  version?: number;
  versions?: string[];
  published?: string;
};

export type TableColumn = {
  name: string;
  title?: string;
  type: string;
};

export type TableRow = {
  expressions?: Expr[];
  when?: string[];
  then: string[];
};

export type Task = {
  applications?: AssetBinding[];
  id: string;
  kind: string;
  app: string;
  title: string;
  state: string;
  attempts: number;
  last?: string;
  due?: string;
  error?: string;
  withheld?: boolean;
  status?: string;
};

export type TaskConfirmation = {
  changeId?: string;
  status?: string;
  link?: string;
  error?: string;
};

export type TaskSummary = {
  id: string;
  title: string;
  state: string;
  answer?: string;
};

export type Team = {
  id: string;
  name: string;
  members: string[];
  grants: Grant[];
};

export type TenantHealth = {
  status: string;
  recoveryError?: string;
  started: string;
  built?: string;
  apps: number;
  queues: QueueHealth[];
  failed: number;
  breakers: Breaker[];
  openBreakers: number;
  connectorsFailing: number;
  endpointsFailing: number;
  observations: ObservationHealth;
  readiness: HealthCondition[];
  lane: LaneHealth;
};

export type TenantLink = {
  id: string;
  organization: string;
  tenant: string;
  root: string;
  connection: string;
  updatedAt?: string;
  content?: string;
};

export type TenantQuota = {
  plan?: string;
  records?: QuotaThresholds;
  storageBytes?: QuotaThresholds;
  dailyWrites?: QuotaThresholds;
  aiTokens?: QuotaThresholds;
  aiCost?: AICostThresholds;
  installedPackages?: QuotaThresholds;
};

export type TenantRecord = {
  id: string;
  name: string;
  settings: Record<string, string>;
  apps: string[];
  projects?: ProjectSummary[];
  members: number;
  status: string;
  since?: string;
};

export type TenantTemplate = {
  name: string;
  title: string;
  description?: string;
  settings?: Record<string, string>;
  adminRoles?: Record<string, string>;
};

export type TenantUsage = {
  tenant: string;
  at: string;
  month: string;
  plan?: string;
  quota?: TenantQuota;
  records: number;
  storageBytes: number;
  writesToday: number;
  writesMonth: number;
  dailyWrites: UsageDay[];
  aiTokens: number;
  aiInputTokens: number;
  aiOutputTokens: number;
  aiCalls: number;
  aiCost: number;
  installedPackages: number;
  metrics: UsageMetric[];
};

export type TenantUsageSummary = {
  records: number;
  storageBytes: number;
  writesToday: number;
  aiTokens: number;
  aiCost: number;
  installedPackages: number;
};

export type TestPlanDescriptor = {
  organization?: OrgSeed;
  name: string;
  title: string;
  roots: AssetRef[];
  at: string;
  samples?: SampleRecords[];
  steps: TestStep[];
};

export type TestStep = {
  read?: boolean;
  type: string;
  id: string;
  action: string;
  payload: string;
  expect: string;
  as?: string;
  advanceSeconds?: number;
  flow?: string;
  step?: string;
  answer?: string;
  function?: FunctionFixture;
  compute?: ComputeFixture;
};

export type Token = {
  id: number;
  step: string;
  branch?: string;
  waits?: string;
  attempts?: number;
  due?: string;
  task?: string;
  child?: string;
  error?: string;
  parent?: number;
  frames?: Frame[];
  input?: unknown;
  outputs?: Record<string, unknown>;
  operation?: string;
  loop?: LoopFrame;
  results?: Record<string, unknown>;
};

export type TokenView = {
  id: string;
  label: string;
  scopes: string[];
  until?: string;
  issued: string;
  lastUsed?: string;
  expired: boolean;
};

export type Tool = {
  name: string;
  description: string;
  properties: Record<string, unknown>;
  required?: string[];
};

export type ToolCall = {
  id: string;
  name: string;
  arguments: unknown;
};

export type Total = {
  day: string;
  member: string;
  model: string;
  calls: number;
  failed: number;
  input: number;
  output: number;
  cost: number;
  reported: number;
  estimated: number;
  costUnknown: number;
};

export type TraceLine = {
  at: string;
  step?: string;
  what: string;
  detail?: string;
  by?: string;
};

export type Transcript = {
  at: string;
  member: string;
  model: string;
  run?: string;
  request: unknown;
  answer: unknown;
  outcome: string;
};

export type TransformExpectation = {
  column: string;
  rule: string;
  value?: string;
};

export type TransformMeasure = {
  fn: string;
  column?: string;
  to: string;
};

export type TransformStep = {
  kind: string;
  markings?: string[];
  columns?: string[];
  from?: string;
  to?: string;
  column?: string;
  type?: string;
  op?: string;
  value?: string;
  formulaExpr?: Expr;
  formula?: string;
  dataset?: string;
  match?: string;
  as?: string;
  outer?: boolean;
  desc?: boolean;
  measures?: TransformMeasure[];
};

export type TransitionInfo = {
  toInput?: string;
  name: string;
  schema: string;
  title: string;
  from: string[];
  to: string[];
  ask?: boolean;
  askReason?: string;
};

export type TxnCall = {
  ref: AssetRef;
  version: number;
  view: string;
  inputs?: TxnSet[];
  resultPath?: string[];
  resultType: Type;
};

export type TxnEffect = {
  writeback: string;
  payload?: TxnSet[];
};

export type TxnForEach = {
  of?: string;
  set?: string;
  range?: TxnRange;
  steps: TxnStep[];
};

export type TxnIntervalFields = {
  subject: string;
  source: string;
  sourceVersion: string;
  sourceRevision: string;
  processingVersion: string;
  since: string;
  until: string;
  openStart: string;
  openEnd: string;
  retired: string;
  review: string;
};

export type TxnIntervals = {
  source: string;
  set: string;
  predecessors: AssetBinding;
  fields: TxnIntervalFields;
};

export type TxnLink = {
  binding: AssetBinding;
  parent: TxnRef;
  child: TxnRef;
};

export type TxnPost = {
  match?: TxnSet[];
  field?: string;
  amount?: Expr;
  subtract?: boolean;
  floor?: boolean;
  on?: Expr;
  conserve?: string[];
  legs?: TxnPostLeg[];
  reverseBy?: string;
};

export type TxnPostLeg = {
  name?: string;
  target?: string;
  direction?: string;
  changes: TxnSet[];
};

export type TxnPropagate = {
  Nodes: string;
  Offset: string;
  Edges: TxnPropagateEdges;
  Demands: TxnPropagateInput[];
  Credits: TxnPropagateInput[];
  Branch: TxnPropagateTarget;
  Leaf: TxnPropagateTarget;
};

export type TxnPropagateEdges = {
  Set: string;
  Parent: string;
  Child: string;
  Ratio: string;
  Loss: string;
};

export type TxnPropagateInput = {
  Set: string;
  Node: string;
  Quantity: string;
  Due: string;
  SourceType: string;
  SourceField: string;
  Label: string;
};

export type TxnPropagateTarget = {
  Type: string;
  Node: string;
  Quantity: string;
  Due: string;
  Start: string;
  Level: string;
  Origin: string;
  Trace: string;
  SourceType: string;
  SourceID: string;
  changes?: TxnSet[];
};

export type TxnRange = {
  from: Expr;
  until: Expr;
  unit: "day" | "hour" | "item";
  step: number;
  limit: number;
};

export type TxnRef = {
  type: string;
  action?: string;
  id?: string;
  via?: string;
};

export type TxnRequest = {
  deferred?: boolean;
  optional?: boolean;
  key?: Expr;
  use: string;
  reply?: string;
  payload?: TxnSet[];
};

export type TxnSet = {
  field: string;
  expr?: Expr;
  from?: string;
};

export type TxnStep = {
  name: string;
  kind: string;
  target?: TxnRef;
  changes?: TxnSet[];
  sequence?: Sequence;
  when?: Expr;
  link?: TxnLink;
  post?: TxnPost;
  effect?: TxnEffect;
  work?: TxnWork;
  call?: TxnCall;
  request?: TxnRequest;
  forEach?: TxnForEach;
  intervals?: TxnIntervals;
  propagate?: TxnPropagate;
  refusals?: Refusal[];
};

export type TxnWork = {
  title: string;
  body?: Expr;
  role?: string;
  structure?: string;
  unit?: Expr;
  member?: Expr;
  due?: Expr;
  answers?: string[];
  key?: Expr;
  close?: boolean;
  dispatch?: boolean;
  next?: string[];
};

export type Type = {
  object?: string;
  kind: string;
  fields?: Record<string, Type>;
  element?: Type;
  resource?: string;
  currency?: string;
  dimension?: string;
};

export type Unit = {
  periods?: Period[];
  id: string;
  name: string;
  kind: string;
  legal?: boolean;
  external?: boolean;
  from?: string;
  until?: string;
  closed?: string;
  calendar?: string;
};

export type UnitDef = {
  dimension: string;
  baseUnit: string;
  factorNum: string;
  factorDen: string;
};

export type Upload = {
  hash: string;
  size: number;
  contentType: string;
  name: string;
};

export type Usage = {
  call?: string;
  applications?: AssetBinding[];
  resource?: AssetRef;
  run?: string;
  at: string;
  member: string;
  agent?: boolean;
  model: string;
  served?: string;
  input: number;
  output: number;
  cacheReadInput?: number;
  cacheWriteInput?: number;
  tokensReported?: boolean;
  tokensEstimated?: boolean;
  cost?: number;
  costReported?: boolean;
  millis: number;
  outcome: string;
};

export type UsageDay = {
  date: string;
  value: number;
  cost?: number;
};

export type UsageMetric = {
  kind: string;
  unit: string;
  used: number;
  cost?: number;
  softLimit?: number;
  hardLimit?: number;
  softCost?: number;
  hardCost?: number;
  trend: UsageDay[];
  sources: UsageSource[];
};

export type UsageSource = {
  key: string;
  title: string;
  app?: string;
  value: number;
  cost?: number;
  objectSet?: ObjectSet;
  path?: string;
};

export type Utterance = {
  seq: number;
  role: string;
  speaker: string;
  text: string;
  final: boolean;
  interrupted?: boolean;
  spokenChars?: number;
  at: string;
};

export type Value = {
  kind: string;
  status: string;
  value?: unknown;
};

export type ValueSchema = {
  type: string;
  nullable?: boolean;
  discriminator?: string;
  variants?: Record<string, ValueSchema>;
  properties?: Record<string, ValueSchema>;
  required?: string[];
  items?: ValueSchema;
  enum?: string[];
  description?: string;
  maxLength?: number;
  minimum?: number;
  maximum?: number;
  minItems?: number;
  maxItems?: number;
};

export type ValueType = {
  name: string;
  title: string;
  description: string;
  base: "text" | "longtext" | "integer" | "decimal" | "float" | "date" | "datetime";
  constraints?: InputConstraints;
  pattern?: string;
  choices?: string[];
};

export type Vendor = {
  id: string;
  name: string;
  baseUrl: string;
  wire: string;
};

export type Verdict = {
  allow: boolean;
  rule: string;
  reason: string;
  role?: string;
  policy?: string;
  layers: Layer[];
  withheld?: string[];
  definition?: string;
};

export type VersionPinBinding = {
  reference: string;
  version: string;
};

export type Versioning = {
  key: string;
  version: string;
  validFrom: string;
  validUntil?: string;
  pin: string;
};

export type View = {
  id: string;
  name: string;
  viewpoint: string;
  kind?: string;
  elements: string[];
  layout?: Record<string, number[]>;
  context?: string[];
  pins?: Pin[];
  asOf?: string;
};

export type Viewpoint = {
  id: string;
  title: string;
  note: string;
  elements: string[];
  context?: string[];
  relationships: string[];
};

export type VoiceConfig = {
  liveAsrModel: string;
  postAsrModel: string;
  ttsModel: string;
  summaryModel: string;
  summaryPrompt: string;
};

export type WebChatMessage = {
  id: string;
  role: string;
  speaker: string;
  body: string;
  refs?: string[];
  attachments?: MessageAttachment[];
  at: string;
};

export type WebChatMessageInput = {
  visitorToken?: string;
  body?: string;
  requestHuman?: boolean;
};

export type WebChatSessionView = {
  tenant: string;
  sessionId: string;
  visitorToken?: string;
  visitorName: string;
  organization?: string;
  contact?: string;
  controller: string;
  agentName?: string;
  closed?: boolean;
  closedAt?: string;
  summary?: string;
  messages: WebChatMessage[];
  updatedAt: string;
};

export type WebChatStartRequest = {
  tenant?: string;
  sessionId?: string;
  visitorToken?: string;
  visitorName: string;
  organization?: string;
  contact?: string;
  initialMessage?: string;
};

export type WindowReference = {
  source: string;
  aggregate?: string;
};

export type WindowSummary = {
  since: string;
  until: string;
  count: number;
  firstAt?: string;
  lastAt?: string;
  first?: string;
  last?: string;
  min?: string;
  max?: string;
  sum?: string;
  mean?: string;
  unit: string;
};

export type Word = {
  text: string;
  app: string;
  area: string;
  kind: string;
  says: Record<string, Said>;
  stale?: boolean;
};

export type WordsView = {
  languages: string[];
  words: Word[];
};

export type WorkDispatch = {
  member?: string;
  role?: string;
  structure?: string;
  unit?: string;
  cause?: string;
  actions?: string[];
};

export type WorkTask = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  title: string;
  body?: string;
  withheld?: boolean;
  ref?: string;
  app: string;
  key?: string;
  candidates: string[];
  assignee?: string;
  due?: string;
  state: "open" | "done" | "canceled";
  answers?: string[];
  answer?: string;
  dispatch?: WorkDispatch;
  queue?: string;
};

export type WorkingState = {
  id: string;
  revision: number;
  created: Stamp;
  changed: Stamp;
  archived?: boolean;
  versionPins?: RecordVersionPin[];
  member: string;
  branch: string;
  type: string;
  draft: string;
  base?: unknown;
  spec: unknown;
  inputs?: unknown;
  edit?: CompositeEdit;
  problems?: string[];
};

export type WorkingStateList = {
  resources: WorkingState[];
};

export type WorkingStateView = {
  record?: WorkingState;
  id: string;
};

export type WorkspaceCreate = {
  id: string;
  name: string;
  language?: string;
  timezone?: string;
};

export type WorkspaceDeleteRequest = {
  reason?: string;
};

export type WorkspaceLifecycleAnswer = {
  tenant: string;
  lifecycle: string;
  deletedAt?: string;
  graceUntil?: string;
};

export const imageRegionLimits = {"maxIDBytes":128,"maxLabelBytes":256,"maxRegions":64} as const;

export const editProposalSchema = {"type":"object","properties":{"edits":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"payload":{"type":"string","description":"The proposed action's JSON inputs"},"revision":{"type":"integer"},"schema":{"type":"string"},"type":{"type":"string"}},"required":["schema","type","id","payload","revision"]},"minItems":1,"maxItems":256},"kind":{"type":"string","enum":["edit-proposal/v1"]}},"required":["kind","edits"]} as const;
