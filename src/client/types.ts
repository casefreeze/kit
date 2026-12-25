// Mirrors contracts/freeze/src/types.rs. Change both together.

export type Fingerprint = string; // 32 bytes as hex

export interface Config {
  token: string;
  officers: string[];
  reviewer: string;
  emergencyWindow: bigint;
  cooldown: bigint;
}

export interface Case {
  holder: string;
  openedBy: string;
  reason: Fingerprint;
  order: Fingerprint | null;
  court: boolean;
  /** 0 once the case has an order. */
  expiresAt: bigint;
  appeal: Fingerprint | null;
  decision: Fingerprint | null;
  closed: boolean;
}
