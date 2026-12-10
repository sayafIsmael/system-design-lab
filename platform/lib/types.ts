/** The contract between the platform (control service, CLI) and each system. */
export interface Reply {
  status: number;
  headers: Record<string, string>;
  body: any;
  ms: number;
}

export interface Step {
  title: string;
  request: string;
  expected: string;
  actual: string;
  pass: boolean;
}

export type FaultTarget = 'cache' | 'database';
export type FaultMode = 'up' | 'down' | 'slow';

export interface ScenarioContext {
  request(method: string, path: string, body?: unknown): Promise<Reply>;
  check(title: string, request: string, expected: string, actual: string, pass: boolean): void;
  fault(target: FaultTarget, mode: FaultMode, latencyMs?: number): void;
  sleep(ms: number): Promise<void>;
  waitHealthy(): Promise<void>;
}

export interface Scenario {
  id: string;
  group: 'happy path' | 'bad input' | 'scale' | 'failure';
  title: string;
  why: string;
  run(ctx: ScenarioContext): Promise<void>;
}

export interface ScenarioResult {
  id: string;
  title: string;
  group: string;
  why: string;
  pass: boolean;
  ms: number;
  steps: Step[];
}

export interface SystemManifest {
  id: string;
  name: string;
  summary: string;
  /** ASCII architecture, one string per line. Node names in [brackets] are coloured by health. */
  architecture: string[];
  /** Every running service: what it is, what it does and what happens without it. */
  services: { id: string; tech: string; role: string; onFailure: string }[];
  flows: Record<string, string[]>;
  decisions: [string, string][];
}
