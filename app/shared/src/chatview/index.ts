/* ═══════════════════════════════════════════════════════════════════════
   CHATVIEW — residual shared surface (i18n, typing presence, types)
   The pre-assistant-ui ChatView renderer/adapter stack was removed in favor
   of `@shared/ui/assistant-ui` (`AssistantConversation`). What remains here
   is consumed by the live surfaces and public API:

   - `types.ts` — RowItem / UnreadDividerDescriptor contracts
   - `typingPresence.ts` — ephemeral typing indicator state (Hub WS `typing`)
   - `failedToastKey.ts` — error-code → toast copy resolver
   - `i18n/resources.ts` — `chatview` namespace resources

   `shared/src/chatview/design/motion.ts` remains for shared reduced-motion
   probes (`shared/src/ui/useExiting.tsx`).
   ══════════════════════════════════════════════════════════════════════ */

// ── Core types ────────────────────────────────────────────────────────

/**
 * A single row/card displayed inside an agent group in the transcript.
 * Core data model for all card types: think, tool, file, sub, approval,
 * route, deploy, attachment, context, session.
 */
export type { RowItem, RowType, AgentRole, UnreadDividerDescriptor } from './types'

// ── Typing presence ────────────────────────────────────────────────────

/**
 * Ephemeral session-scoped typing indicator state fed by inbound Hub WS
 * `typing` frames (auto-dismiss after 3s, plain observer pattern — no
 * zustand dependency).
 */
export {
  useTypingPresence,
  handleIncomingTyping,
  clearTyping,
  subscribe,
  getTypingUserIds,
} from './typingPresence'

// ── i18n resources ─────────────────────────────────────────────────────

/**
 * i18next resources for the 'chatview' namespace. Consumers must load
 * `chatviewResources` under `CHATVIEW_I18N_NAMESPACE` into their
 * I18nextProvider.
 */
export { CHATVIEW_I18N_NAMESPACE, chatviewResources } from './i18n/resources'
export type { TransKey, Locale } from './i18n/resources'
