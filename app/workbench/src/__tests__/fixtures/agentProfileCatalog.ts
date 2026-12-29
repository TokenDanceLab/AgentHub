import type {
  MarketTemplate,
  AgentConfig,
} from '../../pages/AgentsPage';
import { AGENT_PROFILE_CATALOG } from './agentProfileCatalogData';
import {
  agentProfileCatalogToConfig,
  agentProfileCatalogToMarketTemplate,
  uniqueSorted,
} from './agentProfileCatalogHelpers';

/* ═══════════════════════════════════════════════════════════════════════
   agentProfileCatalog — thin public facade for AgentProfile fixtures.

   Types → agentProfileCatalogTypes
   Static rows → agentProfileCatalogData
   Pure mappers → agentProfileCatalogHelpers
   ═══════════════════════════════════════════════════════════════════════ */

export type {
  AgentApprovalMode,
  AgentMemorySource,
  AgentProfileCatalogItem,
  AgentProfileVisibility,
  AgentRuntimeId,
  AgentTargetPreference,
} from './agentProfileCatalogTypes';

export { AGENT_PROFILE_CATALOG } from './agentProfileCatalogData';
export {
  agentConfigToAgentSpecFixture,
  agentProfileCatalogToConfig,
  agentProfileCatalogToMarketTemplate,
  normalizeSpecId,
  toApprovalPolicySpec,
  toMCPServerSpec,
  toMemoryPolicySpec,
  toTargetPreferenceSpec,
  toToolSpecId,
  toolPermissionsFromAllowlist,
  uniqueSorted,
} from './agentProfileCatalogHelpers';

export const WORKBENCH_AGENT_PROFILE_FIXTURES: AgentConfig[] =
  AGENT_PROFILE_CATALOG.map(agentProfileCatalogToConfig);

export const WORKBENCH_AGENT_MARKET_FIXTURES: MarketTemplate[] =
  AGENT_PROFILE_CATALOG.map(agentProfileCatalogToMarketTemplate);

export const WORKBENCH_AGENT_SKILL_OPTIONS = uniqueSorted(
  AGENT_PROFILE_CATALOG.flatMap((item) => item.configuration.skills),
);

export const WORKBENCH_AGENT_TOOL_OPTIONS = uniqueSorted(
  AGENT_PROFILE_CATALOG.flatMap((item) => item.configuration.toolAllowlist),
);
