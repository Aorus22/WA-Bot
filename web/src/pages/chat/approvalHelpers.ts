import type { ApprovalOption, BotApproval } from "@/lib/api"

export const DENY_ONLY_NOTE =
	"This request can't be approved here because some details can't be shown. Open WhatsApp on your phone to approve it."

export const NO_OPTIONS_NOTE =
	"Open WhatsApp on your phone to answer this request."

/** Accidental-click guard duration after an approval card swaps or updates. */
export const APPROVAL_GUARD_MS = 500

export function replaceAssistant(text: string, assistantName: string): string {
	const name = assistantName.trim() || "Muse"
	return text.replaceAll("{assistant}", name)
}

export function isAllowKind(kind: string): boolean {
	return kind.startsWith("allow_") || kind === "auto_allow"
}

export function isDenyKind(kind: string): boolean {
	return kind.startsWith("deny")
}

export function approvalTitle(approval: BotApproval, assistantName: string): string {
	const raw = approval.title?.trim()
		? approval.title
		: approval.question?.trim()
			? approval.question
			: approval.payloadType === "device"
				? "Allow {assistant} to use your device?"
				: "Approval required"
	return replaceAssistant(raw, assistantName)
}

/** Returns `permission_question.text` when both title and question exist and differ. */
export function approvalSecondaryQuestion(approval: BotApproval, assistantName: string): string | null {
	const t = approval.title?.trim() ?? ""
	const q = approval.question?.trim() ?? ""
	if (t && q && t !== q) {
		return replaceAssistant(q, assistantName)
	}
	return null
}

/** Order: one-time allow, other allows, neutral/unknown kinds, then denies. */
export function sortApprovalOptions(options: ApprovalOption[] | undefined | null): ApprovalOption[] {
	const allowOnce: ApprovalOption[] = []
	const allowOther: ApprovalOption[] = []
	const neutral: ApprovalOption[] = []
	const denies: ApprovalOption[] = []
	for (const opt of options ?? []) {
		if (opt.kind === "allow_once") {
			allowOnce.push(opt)
		} else if (isAllowKind(opt.kind)) {
			allowOther.push(opt)
		} else if (isDenyKind(opt.kind)) {
			denies.push(opt)
		} else {
			neutral.push(opt)
		}
	}
	return [...allowOnce, ...allowOther, ...neutral, ...denies]
}

/**
 * Fingerprint of ALL shown approval content (excluding `state`, `error`,
 * `decision`, and `outcomeLabel`) used for the 500 ms accidental-click guard.
 */
export function approvalGuardKey(approval: BotApproval): string {
	return JSON.stringify({
		approval_id: approval.approvalId ?? "",
		message_revision: approval.messageRevision ?? 0,
		editable_message_available: Boolean(approval.editableMessageAvailable),
		payload_type: approval.payloadType ?? "",
		presentation_kind: approval.presentationKind ?? "",
		title: approval.title ?? "",
		question: approval.question ?? "",
		purpose_summary: approval.purposeSummary ?? "",
		summary_title: approval.summaryTitle ?? "",
		review_text: approval.reviewText ?? "",
		permission_caption: approval.permissionCaption ?? "",
		attention_label: approval.attentionLabel ?? "",
		rich_explanation: approval.richExplanation ?? "",
		scope_summary: approval.scopeSummary ?? "",
		footer: approval.footer ?? "",
		host: approval.host ?? "",
		method: approval.method ?? "",
		policy_subject: approval.policySubject ?? "",
		payload_preview: approval.payloadPreview ?? "",
		expires_at_ms: approval.expiresAtMs ?? 0,
		deny_only: Boolean(approval.denyOnly),
		detail_rows: (approval.detailRows ?? []).map((r) => ({ label: r.label ?? "", value: r.value ?? "" })),
		preview_blocks: (approval.previewBlocks ?? []).map((b) => ({
			type: b.type ?? "",
			label: b.label ?? "",
			text: b.text ?? "",
			rows: (b.rows ?? []).map((r) => ({ label: r.label ?? "", value: r.value ?? "" })),
			items: b.items ?? [],
			links: (b.links ?? []).map((l) => ({ label: l.label ?? "", url: l.url ?? "" })),
			attachments: (b.attachments ?? []).map((a) => ({
				kind: a.kind ?? "",
				fileName: a.fileName ?? "",
				sizeBytes: a.sizeBytes ?? 0,
			})),
		})),
		options: (approval.options ?? []).map((o) => ({
			kind: o.kind ?? "",
			labelText: o.labelText ?? "",
			alwaysScope: o.alwaysScope ?? "",
		})),
	})
}

export function approvalButtonsEnabled(approval: BotApproval): boolean {
	return approval.state === "pending" && (approval.options ?? []).length > 0
}

export function approvalStatusNote(approval: BotApproval): string | null {
	switch (approval.state) {
		case "sending":
			return "Sending..."
		case "sent":
			return "Sent — waiting for confirmation"
		case "expired":
			return "Expired"
		case "settled":
			return approval.outcomeLabel?.trim() ? approval.outcomeLabel : "Answered on another device"
		case "pending":
			return approval.error?.trim() ? approval.error : null
		default:
			return null
	}
}

export function isClickGuarded(sinceMs: number | null, nowMs: number): boolean {
	return sinceMs !== null && nowMs - sinceMs < APPROVAL_GUARD_MS
}

export function formatApprovalSize(bytes: number | undefined): string {
	if (!bytes || bytes <= 0) return ""
	if (bytes < 1024) return `${bytes} B`
	if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
	return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

export function formatApprovalExpiry(expiresAtMs: number | undefined): string | null {
	if (!expiresAtMs || expiresAtMs <= 0) return null
	const dt = new Date(expiresAtMs)
	if (Number.isNaN(dt.getTime())) return null
	const hh = String(dt.getHours()).padStart(2, "0")
	const mm = String(dt.getMinutes()).padStart(2, "0")
	return `Expires ${hh}:${mm}`
}
