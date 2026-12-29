import type { AttachmentRef, ComposerAttachment, ComposerIntent, ComposerSubmitResult } from '../composer/types';
import type { EvidenceRef } from '../transcript';
import type {
  AgentHubPlatform,
  AgentHubSurface,
  CheckpointPort,
  PreviewPort,
  RedispatchTaskResult,
  SurfaceCapabilities,
  WorkbenchConversation,
} from './types';

export interface MockPlatformSeed {
  surface?: AgentHubSurface;
  capabilities?: Partial<SurfaceCapabilities>;
  conversations?: WorkbenchConversation[];
  pickFiles?: () => Promise<ComposerAttachment[]>;
  openEvidence?: (evidence: EvidenceRef) => Promise<void>;
  /**
   * Full preview port passthrough (#1967 run-review apply tests). Takes
   * precedence over the `openEvidence`-derived minimal port when both are
   * provided.
   */
  preview?: PreviewPort;
  /** Optional read-only checkpoint port (#1968); omitted = Hub-only surface. */
  checkpoint?: CheckpointPort;
}

export interface MockPlatform extends AgentHubPlatform {
  seed: {
    conversations: WorkbenchConversation[];
  };
  openedEvidence: EvidenceRef[];
  submittedIntents: ComposerIntent[];
  /** Dispatch-only retries recorded by `runs.redispatchTask`. */
  redispatchCalls: Array<{ intent: ComposerIntent; messageId: string }>;
  /** Per-message action calls recorded by `messageActions` (Hub REST wiring). */
  messageActionCalls: Array<
    | { type: 'pin'; messageId: string; sessionId: string }
    | { type: 'unpin'; messageId: string; sessionId: string }
    | { type: 'forward'; messageId: string; targetSessionIds: string[] }
    | { type: 'recall'; messageId: string }
    | { type: 'react'; messageId: string; sessionId: string; emoji: string }
  >;
}

const defaultCapabilities: SurfaceCapabilities = {
  localEdge: false,
  localFiles: false,
  browserPreview: false,
  // New capability domains default to false on the mock surface so tests
  // must explicitly opt in — mirrors the "un-declared = UI hidden" contract.
  approval: false,
  runtimeEvidence: false,
  remoteExecution: false,
  sandbox: false,
};

export function createMockPlatform(seed: MockPlatformSeed = {}): MockPlatform {
  const conversations = seed.conversations ?? [];
  const openedEvidence: EvidenceRef[] = [];
  const submittedIntents: ComposerIntent[] = [];
  const redispatchCalls: Array<{ intent: ComposerIntent; messageId: string }> = [];
  const messageActionCalls: MockPlatform['messageActionCalls'] = [];
  const capabilities: SurfaceCapabilities = {
    ...defaultCapabilities,
    ...seed.capabilities,
  };

  return {
    surface: seed.surface ?? 'web',
    capabilities,
    seed: {
      conversations,
    },
    openedEvidence,
    submittedIntents,
    redispatchCalls,
    messageActionCalls,
    messageActions: {
      async pinMessage(messageId: string, sessionId: string): Promise<void> {
        messageActionCalls.push({ type: 'pin', messageId, sessionId });
      },
      async unpinMessage(messageId: string, sessionId: string): Promise<void> {
        messageActionCalls.push({ type: 'unpin', messageId, sessionId });
      },
      async forwardMessage(messageId: string, targetSessionIds: string[]): Promise<void> {
        messageActionCalls.push({ type: 'forward', messageId, targetSessionIds });
      },
      async recallMessage(messageId: string): Promise<void> {
        messageActionCalls.push({ type: 'recall', messageId });
      },
      async addMessageReaction(messageId: string, sessionId: string, reaction: { emoji: string }): Promise<void> {
        messageActionCalls.push({ type: 'react', messageId, sessionId, emoji: reaction.emoji });
      },
    },
    conversations: {
      async list() {
        return conversations;
      },
    },
    ...(seed.pickFiles
      ? {
          attachments: {
            pickFiles: seed.pickFiles,
            async uploadAttachment(file: File): Promise<AttachmentRef> {
              return {
                id: `mock-attachment-${file.name}`,
                name: file.name,
                original_name: file.name,
                size: file.size,
                mime_type: file.type || 'application/octet-stream',
              };
            },
          },
        }
      : {}),
    ...(seed.preview
      ? { preview: seed.preview }
      : seed.openEvidence
        ? {
            preview: {
              async openEvidence(evidence: EvidenceRef): Promise<void> {
                openedEvidence.push(evidence);
                await seed.openEvidence?.(evidence);
              },
            },
          }
        : {}),
    ...(seed.checkpoint ? { checkpoint: seed.checkpoint } : {}),
    runs: {
      async submitComposerIntent(intent: ComposerIntent): Promise<ComposerSubmitResult> {
        submittedIntents.push(intent);
        return {
          intentId: `mock-intent-${submittedIntents.length}`,
        };
      },
      async redispatchTask(intent: ComposerIntent, messageId: string): Promise<RedispatchTaskResult> {
        redispatchCalls.push({ intent, messageId });
        return {
          taskId: `mock-task-${redispatchCalls.length}`,
        };
      },
    },
  };
}
