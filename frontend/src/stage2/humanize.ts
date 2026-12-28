import { ApiProblemError } from '../api/client';
import type { ProblemDetails } from '../types/api';

const NODE_TYPE_LABELS: Record<string, string> = {
  plan_input: '起手構想 (Plan Input)',
  strategy: '商業策略 (Strategy)',
  business_model: '商業模式 (Business Model)',
  goal: '核心目標 (Goal)',
  plan: '執行計畫 (Plan)',
  promise: '客戶承諾 (Promise)',
  segment: '目標客群 (Segment)',
  offer: '產品方案與定價 (Offer)',
  channel: '推廣通路 (Channel)',
  assumption: '關鍵假設 (Assumption)',
  mechanism: '運作機制 (Mechanism)',
  feature: '產品功能 (Feature)',
  spec: '系統規格 (Spec)',
  api: '介面規格 (API)',
  database: '資料結構 (Database)',
  integration: '系統整合 (Integration)',
  build: '建置與交付 (Build)',
};

const LIFECYCLE_STATE_LABELS: Record<string, string> = {
  Proposed: '討論提案中 (Proposed)',
  Active: '已生效 (Active)',
  Stale: '需重新檢視 (Stale)',
  LikelyOverturned: '可能推翻 (Likely Overturned)',
  Superseded: '已被取代 (Superseded)',
  Dropped: '已棄用 (Dropped)',
};

const PLAN_STATUS_LABELS: Record<string, string> = {
  clarifying: '訪談釐清中',
  ready: '已就緒，可發佈確認',
  applied: '已套用至決策圖譜',
  archived: '已封存',
};

const GATE_STATE_LABELS: Record<string, string> = {
  pending: '等待審查簽核',
  active: '已核准生效',
  rejected: '已退回調整',
  expired: '審查已逾時',
};

const RISK_TIER_LABELS: Record<string, string> = {
  low: '一般調整（低風險）',
  high: '需團隊審查（高風險）',
};

const ROLE_LABELS: Record<string, string> = {
  seller: '商業負責人 (Seller)',
  builder: '產品建置者 (Builder)',
  operations: '營運團隊 (Operations)',
  bu_owner: '事業群負責人 (BU Owner)',
  auditor: '合規稽核員 (Auditor · 唯讀)',
  platform_admin: '平台管理員 (Platform Admin)',
  agent: 'AI 協作代理 (Agent)',
};

const LAYER_LABELS: Record<string, string> = {
  business: '商業定位與承諾 (Business)',
  product: '產品方案與體驗 (Product)',
  technical: '技術規格與實作 (Technical)',
};

const LAYER_OWNER_LABELS: Record<string, string> = {
  business: '商業負責人 / 事業群負責人',
  product: '營運團隊 / 產品規劃',
  technical: '產品建置與工程團隊',
};

const EDGE_TYPE_LABELS: Record<string, string> = {
  supports: '支撐',
  implements: '實作落實',
  depends_on: '相依於',
  validated_by: '驗證依據',
  contradicts: '衝突抵觸',
};

const GATE_ID_LABELS: Record<string, string> = {
  promise_change: '客戶承諾異動審查',
  drop_paying_customer: '付費客戶下線遷移審查',
  Gate1: '技術規格與建置核可 (Gate 1)',
  Gate2: '發佈準備審查 (Gate 2)',
  TCA: '技術合規審查 (TCA)',
  Gate3: '上線驗收審查 (Gate 3)',
};

const DELEGATION_STATUS_LABELS: Record<string, string> = {
  none: '尚未委派',
  delegated: '已委派',
  building: 'Agent 實作中',
  delivered: '已交付',
  stale: '已過期',
  revoked: '已撤銷',
};

export function humanizeNodeType(nodeType: string): string {
  return NODE_TYPE_LABELS[nodeType] || nodeType;
}

export function humanizeLifecycleState(state: string): string {
  return LIFECYCLE_STATE_LABELS[state] || state;
}

export function humanizePlanStatus(status: string): string {
  return PLAN_STATUS_LABELS[status] || status;
}

export function humanizeGateState(state: string): string {
  return GATE_STATE_LABELS[state] || state;
}

export function humanizeRiskTier(tier: string): string {
  return RISK_TIER_LABELS[tier] || tier;
}

export function humanizeRole(role: string): string {
  return ROLE_LABELS[role] || role;
}

export function humanizeRoles(roles: string[]): string {
  if (!roles || roles.length === 0) return '未指定角色';
  return roles.map((r) => humanizeRole(r)).join('、');
}

export function humanizeLayer(layer: string): string {
  return LAYER_LABELS[layer] || layer;
}

export function humanizeLayerOwner(layer: string): string {
  return LAYER_OWNER_LABELS[layer] || '';
}

export function humanizeEdgeType(edgeType: string): string {
  return EDGE_TYPE_LABELS[edgeType] || edgeType;
}

export function humanizeGateId(gateId: string): string {
  return GATE_ID_LABELS[gateId] || gateId;
}

export function humanizeDelegationStatus(
  status: string,
  completedNodes?: number,
  totalNodes?: number,
): string {
  if (status === 'building' && typeof totalNodes === 'number' && totalNodes > 0) {
    return `Agent 實作中 ${completedNodes ?? 0}/${totalNodes}`;
  }
  return DELEGATION_STATUS_LABELS[status] || status;
}

export function humanizeEligibilityReason(
  reason: string,
  options?: { hasPriorDelivered?: boolean },
): string {
  switch (reason) {
    case 'gate_pending':
      return '待簽核完成後可委派';
    case 'gate_not_passed':
      return '尚有未通過或已過期之審查關卡';
    case 'plan_not_applied':
      return options?.hasPriorDelivered
        ? '前版已交付（重開規劃中），完成新版釐清並重新套用後可再次委派'
        : '計畫尚未套用至決策圖譜，請先套用計畫後再委派';
    case 'no_agent_profile':
      return '尚未設定個人 Coding Agent 偏好（Agent 類型與本機工作目錄）';
    case 'no_active_pat':
      return '尚未核發啟用中的個人 PAT 權杖';
    case 'role_forbidden':
      return '目前角色無權限建立個人 Agent 委派';
    default:
      return reason;
  }
}

export interface HumanizedErrorInfo {
  title: string;
  message: string;
  nextStep: string;
  code?: string;
}

function extractProblemDetails(error: unknown): {
  code?: string;
  status?: number;
  title?: string;
  detail?: string;
  rawMessage: string;
} {
  if (error instanceof ApiProblemError) {
    const p: ProblemDetails = error.problem;
    return {
      code: p.code,
      status: p.status,
      title: p.title,
      detail: p.detail,
      rawMessage: p.detail || error.message,
    };
  }
  if (error && typeof error === 'object' && 'problem' in error) {
    const p = (error as { problem?: Partial<ProblemDetails> }).problem;
    if (p) {
      return {
        code: p.code,
        status: p.status,
        title: p.title,
        detail: p.detail,
        rawMessage: p.detail || p.title || '請求失敗',
      };
    }
  }
  if (error instanceof Error) {
    return { rawMessage: error.message };
  }
  return { rawMessage: String(error || '發生未知錯誤') };
}

/**
 * Translates backend RFC 7807 ProblemDetails / domain codes into plain-language
 * explanations and actionable next steps for non-engineering participants.
 */
export function humanizeError(error: unknown): HumanizedErrorInfo {
  const info = extractProblemDetails(error);
  const code = (info.code || '').toUpperCase();
  const rawLower = `${info.title || ''} ${info.detail || ''} ${info.rawMessage}`.toLowerCase();

  if (
    code === 'RESTRICTED_GROUP_PUBLISH_FORBIDDEN' ||
    rawLower.includes('restricted_group_publish_forbidden') ||
    (rawLower.includes('visibility_group') && rawLower.includes('restricted'))
  ) {
    return {
      code: info.code,
      title: '無法發佈至目前工作區（受限群組保護）',
      message:
        '此計畫引用了受限權限群組的機密脈絡或來源資料，為避免跨群組資料外洩，系統已自動阻擋發佈。',
      nextStep:
        '下一步：請移除引用受限群組的來源項目，或改由擁有該受限群組權限的成員在對應工作區建立與發佈計畫。',
    };
  }

  if (
    code === 'SOD_AUTHOR_APPROVAL_FORBIDDEN' ||
    rawLower.includes('sod_author_approval_forbidden') ||
    rawLower.includes('cannot approve their own') ||
    rawLower.includes('author or modifier cannot approve')
  ) {
    return {
      code: info.code,
      title: '需由其他成員審查簽核（職責分離規範）',
      message:
        '依職責分離（SoD）規範，提案者不可自行簽核，正等待其他角色（如 BU Owner / Seller）審查。',
      nextStep:
        '下一步：請通知其他具簽核權限的團隊成員（例如 BU Owner 或 Seller）登入並完成審查核准。',
    };
  }

  if (
    code === 'GATE_TARGET_DRIFTED' ||
    rawLower.includes('gate_target_drifted') ||
    rawLower.includes('target version drifted') ||
    rawLower.includes('drifted')
  ) {
    return {
      code: info.code,
      title: '決策內容已更新，請重新確認後簽核',
      message: '決策內容已有新版本，請重新檢視最新規格後再簽核。',
      nextStep:
        '下一步：請重新載入並確認最新的決策內容與版本，再重新執行審查簽核。',
    };
  }

  if (
    code === 'MISSING_REQUIRED_BINDING' ||
    code === 'INVALID_GATE_BINDING' ||
    rawLower.includes('missing_required_binding') ||
    rawLower.includes('customer_migration_plan_digest')
  ) {
    return {
      code: info.code,
      title: '尚未填寫必要的客戶遷移或風險說明',
      message:
        '此調整屬於高風險異動（例如影響既有付費客戶），發佈前必須先提供清楚的風險與客戶遷移說明。',
      nextStep:
        '下一步：請於頁面上補充「客戶遷移說明」或必要欄位內容後，再重新送出套用計畫。',
    };
  }

  if (code === 'TERMINAL_STATE_IMMUTABLE' || rawLower.includes('terminal decision node')) {
    return {
      code: info.code,
      title: '此決策已結案，無法再修改',
      message: '此決策節點已處於「已被取代」或「已棄用」的最終狀態，為保留完整稽核軌跡不允許再改寫。',
      nextStep: '下一步：若需提出新方向，請發起新的計畫或建立新的決策項目。',
    };
  }

  if (
    code === 'VERSION_CONFLICT' ||
    code === 'ETAG_MISMATCH' ||
    info.status === 409 ||
    info.status === 412
  ) {
    return {
      code: info.code,
      title: '內容已被其他成員更新',
      message: '在您檢視或編輯期間，這個項目已經有較新的儲存版本，系統已保護資料避免互相覆蓋。',
      nextStep: '下一步：請重新整理以取得最新版本內容，確認後再送出您的修改。',
    };
  }

  if (info.status === 403 || code === 'FORBIDDEN') {
    return {
      code: info.code,
      title: '目前權限無法執行此操作',
      message:
        '您目前的角色或授權群組無法修改或存取這項內容（例如唯讀稽核員無法編輯、留言或簽核）。',
      nextStep: '下一步：請確認目前的登入角色與所屬工作區權限，或請具備權限的成員協助處理。',
    };
  }

  if (info.status === 404 || code === 'NOT_FOUND') {
    return {
      code: info.code,
      title: '找不到對應的決策或討論資料',
      message: '目標項目可能尚未正式套用發佈、已被移除，或您目前沒有權限檢視。',
      nextStep: '下一步：請回到工作區總覽重新整理後再試。',
    };
  }

  if (code === 'PLAN_ARCHIVED' || rawLower.includes('plan_archived')) {
    return {
      code: info.code,
      title: '此計畫已封存，無法修改',
      message:
        '此計畫已處於封存（Archived）狀態，為保留完整紀錄，不允許再回答、略過問題或推進階段。',
      nextStep: '下一步：若需繼續規劃，請建立新的計畫。',
    };
  }

  if (
    code === 'REQUIRED_QUESTION_CANNOT_SKIP' ||
    rawLower.includes('required_question_cannot_skip')
  ) {
    return {
      code: info.code,
      title: '必答題無法略過',
      message: '此題為必填釐清問題，必須選擇或填寫回答後才能繼續推進計畫。',
      nextStep: '下一步：請選擇對應選項或填寫補充說明後送出回答。',
    };
  }

  if (
    code === 'QUESTION_ALREADY_SKIPPED' ||
    rawLower.includes('question_already_skipped')
  ) {
    return {
      code: info.code,
      title: '此題已略過並鎖定',
      message: '這道選答題先前已被略過並鎖定，不可再補答或重複略過。',
      nextStep: '下一步：請重新整理或檢視其他待確認問題。',
    };
  }

  if (
    code === 'QUESTION_ALREADY_ANSWERED' ||
    rawLower.includes('question_already_answered')
  ) {
    return {
      code: info.code,
      title: '此題已完成作答',
      message: '這道釐清問題已經有確認的回答紀錄，無法再改為略過。',
      nextStep: '下一步：請檢視已確認的對話紀錄，或處理其他待確認問題。',
    };
  }

  if (
    code === 'REQUIRED_QUESTIONS_PENDING' ||
    rawLower.includes('required_questions_pending')
  ) {
    return {
      code: info.code,
      title: '目前階段尚有必答題未完成',
      message: '在推進至下一階段或完成釐清前，必須先完成目前階段的所有必答問題。',
      nextStep: '下一步：請先完成標示為「必答」的釐清問題後，再點選確認推進。',
    };
  }

  if (
    code === 'INVALID_LAYER_TRANSITION' ||
    rawLower.includes('invalid_layer_transition')
  ) {
    return {
      code: info.code,
      title: '目前狀態無法推進釐清階段',
      message:
        '只有在「訪談釐清中」狀態才能推進至下一階段；若計畫已就緒或已套用，無需再推進階段。',
      nextStep: '下一步：請重新確認目前計畫狀態與右側規格樹後再操作。',
    };
  }

  if (info.status === 400 || info.status === 422) {
    if (code === 'DELEGATION_INELIGIBLE') {
      return {
        code: info.code,
        title: '目前尚不符合委派條件',
        message: info.detail || info.rawMessage,
        nextStep:
          '下一步：請確認計畫已套用、所有審查關卡皆已通過，且已設定個人 Agent 偏好與有效 PAT 權杖。',
      };
    }
    return {
      code: info.code,
      title: '輸入內容格式或條件尚未完成',
      message: info.detail || info.rawMessage,
      nextStep: '下一步：請檢查欄位內容是否完整或符合要求後再試一次。',
    };
  }

  return {
    code: info.code,
    title: info.title || '操作暫時無法完成',
    message: info.detail || info.rawMessage,
    nextStep: '下一步：請稍後再試，或重新整理頁面確認最新狀態。',
  };
}

export function formatHumanError(error: unknown): string {
  const h = humanizeError(error);
  return `${h.title}：${h.message} ${h.nextStep}`;
}

/**
 * Translates backend inline gate `sod_blocked_reason` into clear non-engineer
 * handoff guidance.
 */
export function humanizeSodNotice(
  sodBlockedReason?: string,
  missingRoles?: string[],
): { message: string; nextStep: string } {
  const reason = (sodBlockedReason || '').toLowerCase();
  const rolesHint =
    missingRoles && missingRoles.length > 0
      ? humanizeRoles(missingRoles)
      : 'BU Owner / Seller';

  if (reason.includes('author or modifier') || reason.includes('cannot approve their own')) {
    return {
      message:
        '依職責分離（SoD）規範，提案者不可自行簽核，正等待其他角色（如 BU Owner / Seller）審查。',
      nextStep: `等待交棒給：${rolesHint}`,
    };
  }

  if (reason.includes('auditor')) {
    return {
      message: '您目前以唯讀稽核員身分檢視，依規範不可執行簽核核准或退回操作。',
      nextStep: `需由具備寫入與審查權限的角色（${rolesHint}）完成簽核。`,
    };
  }

  if (reason.includes('agent')) {
    return {
      message: 'AI 代理帳號不可自行通過高風險審查閘門，必須由人類團隊成員確認簽核。',
      nextStep: `等待人員審查：${rolesHint}`,
    };
  }

  if (reason.includes('already submitted')) {
    return {
      message: '您已完成個人審查決定，正等待其他必要審查成員接手完成剩餘簽核。',
      nextStep: `尚待審查角色：${rolesHint}`,
    };
  }

  if (reason.includes('does not hold a required approver role')) {
    return {
      message: `您目前的角色非此項目的指定審查角色，正等待 ${rolesHint} 進行審查。`,
      nextStep: `請交棒給：${rolesHint}`,
    };
  }

  return {
    message: sodBlockedReason || `正等待 ${rolesHint} 完成審查簽核。`,
    nextStep: `待簽核角色：${rolesHint}`,
  };
}
