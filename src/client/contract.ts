import type { Case, Fingerprint } from "./types.js";

/** The contract calls the kit will wrap. Not implemented yet. */
export interface CaseFreezeClient {
  freeze(officer: string, holder: string, reason: Fingerprint): Promise<bigint>;
  freezeWithOrder(
    officer: string,
    second: string,
    holder: string,
    reason: Fingerprint,
    order: Fingerprint,
    court: boolean,
  ): Promise<bigint>;
  confirm(officer: string, caseId: bigint, order: Fingerprint, court: boolean): Promise<void>;
  releaseExpired(caseId: bigint): Promise<void>;
  withdraw(officer: string, caseId: bigint): Promise<void>;
  release(officer: string, second: string, caseId: bigint): Promise<void>;
  appeal(caseId: bigint, appeal: Fingerprint): Promise<void>;
  decide(caseId: bigint, upheld: boolean, decision: Fingerprint): Promise<void>;
  getCase(caseId: bigint): Promise<Case>;
  openCases(holder: string): Promise<number>;
  bypassed(holder: string): Promise<boolean>;
}
