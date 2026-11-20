export interface Scope {
  repository: string;
  composition: string;
  target: string;
}
export interface Session {
  csrf: string;
  expiresAt: string;
}
export interface Input {
  name: string;
  sha: string;
  position: number;
}
export interface Step {
  input: Input;
  state: string;
  conflicts?: string[];
}
export interface Report {
  state: string;
  preserved?: boolean;
  resultCommit?: string;
  resultTree?: string;
  finishedAt: string;
  snapshot: { inputs: Input[]; definitionDigest: string; observedAt: string };
  steps: Step[];
}
export interface Definition {
  version: string;
  mode: string;
  target: string;
  missingSourcePolicy?: string;
  definition: { id: string; base: string; sources: string[] };
}
export interface Revision {
  id: string;
  definitionVersion: string;
  report: Report;
  definition: Definition;
}
export interface Publication {
  revision: string;
  commit: string;
}
export interface Inspection {
  version: string;
  state: {
    definitions: Record<string, Definition>;
    revisions: Record<string, Revision>;
    targets: Record<string, Publication>;
  };
  observedRefs: Record<string, string>;
}
export interface Job {
  id: string;
  action: string;
  state: string;
  updatedAt: string;
  inspectionVersion?: string;
  result?: {
    failure?: { code: string; message: string };
    reconciliation?: {
      changes?: { name: string; state: string; integration?: string }[];
    };
  };
}
export interface Recovery {
  backupId?: string;
  inspectionVersion?: string;
}
