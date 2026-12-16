import { useState } from "react"
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Checkbox } from "@/components/ui/checkbox"
import { Plus, Trash2 } from "lucide-react"
import { api, type Chat, type Message, type InteractiveSectionMeta } from "@/lib/api"
import { toast } from "sonner"
import { BoxedList } from "@/components/ui/boxed-list"

export function PollDialog({ open, onOpenChange, chatId }: {
	open: boolean
	onOpenChange: (open: boolean) => void
	chatId: string
}) {
	const [question, setQuestion] = useState("")
	const [options, setOptions] = useState<string[]>(["", ""])
	const [multiSelect, setMultiSelect] = useState(false)
	const [sending, setSending] = useState(false)

	const send = async () => {
		const cleaned = options.map((o) => o.trim()).filter(Boolean)
		if (!question.trim() || cleaned.length < 2) {
			toast.error("Poll needs a question and at least 2 options")
			return
		}
		setSending(true)
		try {
			await api.sendPoll(chatId, question.trim(), cleaned, multiSelect)
			setQuestion("")
			setOptions(["", ""])
			setMultiSelect(false)
			onOpenChange(false)
		} catch (err) {
			toast.error("Failed to send poll: " + (err as Error).message)
		} finally {
			setSending(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="sm:max-w-md">
				<DialogHeader>
					<DialogTitle>Create poll</DialogTitle>
					<DialogDescription>Ask a question with selectable options.</DialogDescription>
				</DialogHeader>
				<div className="flex flex-col gap-3">
					<Input
						placeholder="Question"
						value={question}
						onChange={(e) => setQuestion(e.target.value)}
						autoFocus
					/>
					<div className="flex flex-col gap-2">
						{options.map((opt, i) => (
							<div key={i} className="flex items-center gap-2">
								<Input
									placeholder={`Option ${i + 1}`}
									value={opt}
									onChange={(e) => setOptions(options.map((o, j) => (j === i ? e.target.value : o)))}
									onKeyDown={(e) => {
										if (e.key === "Enter") {
											e.preventDefault()
											send()
										}
									}}
								/>
								{options.length > 2 && (
									<Button
										variant="ghost"
										size="icon"
										onClick={() => setOptions(options.filter((_, j) => j !== i))}
									>
										<Trash2 className="h-4 w-4" />
									</Button>
								)}
							</div>
						))}
					</div>
					<Button
						variant="outline"
						size="sm"
						className="w-fit"
						disabled={options.length >= 12}
						onClick={() => setOptions([...options, ""])}
					>
						<Plus className="h-4 w-4" /> Add option
					</Button>
					<label className="flex items-center gap-2 text-sm">
						<Checkbox checked={multiSelect} onCheckedChange={(v) => setMultiSelect(Boolean(v))} />
						Allow multiple answers
					</label>
				</div>
				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
					<Button onClick={send} disabled={sending}>Send</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}

export function LocationDialog({ open, onOpenChange, chatId }: {
	open: boolean
	onOpenChange: (open: boolean) => void
	chatId: string
}) {
	const [lat, setLat] = useState("")
	const [lng, setLng] = useState("")
	const [name, setName] = useState("")
	const [address, setAddress] = useState("")
	const [live, setLive] = useState(false)
	const [sending, setSending] = useState(false)

	const send = async () => {
		const latitude = parseFloat(lat)
		const longitude = parseFloat(lng)
		if (!Number.isFinite(latitude) || !Number.isFinite(longitude)) {
			toast.error("Enter valid coordinates")
			return
		}
		setSending(true)
		try {
			await api.sendLocation(chatId, latitude, longitude, name.trim(), address.trim(), live)
			setLat("")
			setLng("")
			setName("")
			setAddress("")
			setLive(false)
			onOpenChange(false)
		} catch (err) {
			toast.error("Failed to share location: " + (err as Error).message)
		} finally {
			setSending(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="sm:max-w-md">
				<DialogHeader>
					<DialogTitle>Share location</DialogTitle>
					<DialogDescription>Share coordinates as a pin or a live location.</DialogDescription>
				</DialogHeader>
				<div className="flex flex-col gap-3">
					<div className="flex gap-2">
						<Input placeholder="Latitude (e.g. -6.2088)" value={lat} onChange={(e) => setLat(e.target.value)} />
						<Input placeholder="Longitude (e.g. 106.8456)" value={lng} onChange={(e) => setLng(e.target.value)} />
					</div>
					<Input placeholder="Name (optional)" value={name} onChange={(e) => setName(e.target.value)} />
					<Input placeholder="Address (optional)" value={address} onChange={(e) => setAddress(e.target.value)} />
					<label className="flex items-center gap-2 text-sm">
						<Checkbox checked={live} onCheckedChange={(v) => setLive(Boolean(v))} />
						Share live location
					</label>
				</div>
				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
					<Button onClick={send} disabled={sending}>Share</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}

export function ContactDialog({ open, onOpenChange, chatId }: {
	open: boolean
	onOpenChange: (open: boolean) => void
	chatId: string
}) {
	const [name, setName] = useState("")
	const [phone, setPhone] = useState("")
	const [sending, setSending] = useState(false)

	const send = async () => {
		if (!name.trim() || !phone.trim()) {
			toast.error("Name and phone number are required")
			return
		}
		setSending(true)
		try {
			await api.sendContact(chatId, name.trim(), phone.trim())
			setName("")
			setPhone("")
			onOpenChange(false)
		} catch (err) {
			toast.error("Failed to share contact: " + (err as Error).message)
		} finally {
			setSending(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="sm:max-w-md">
				<DialogHeader>
					<DialogTitle>Share contact</DialogTitle>
					<DialogDescription>Send a contact card to this chat.</DialogDescription>
				</DialogHeader>
				<div className="flex flex-col gap-3">
					<Input placeholder="Contact name" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
					<Input placeholder="Phone number (e.g. +62812…)" value={phone} onChange={(e) => setPhone(e.target.value)}
						onKeyDown={(e) => {
							if (e.key === "Enter") {
								e.preventDefault()
								send()
							}
						}}
					/>
				</div>
				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
					<Button onClick={send} disabled={sending}>Share</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}

export function ForwardDialog({ open, onOpenChange, message, chats, currentChatId, onForwarded }: {
	open: boolean
	onOpenChange: (open: boolean) => void
	message: Message | null
	chats: Chat[]
	currentChatId: string
	onForwarded?: () => void
}) {
	const [selected, setSelected] = useState<Set<string>>(new Set())
	const [sending, setSending] = useState(false)

	const toggle = (id: string) => {
		setSelected((prev) => {
			const next = new Set(prev)
			if (next.has(id)) next.delete(id)
			else if (next.size < 5) next.add(id)
			return next
		})
	}

	const send = async () => {
		if (!message || selected.size === 0) return
		setSending(true)
		try {
			await api.forwardMessage(currentChatId, message.id, [...selected])
			toast.success(`Forwarded to ${selected.size} chat${selected.size === 1 ? "" : "s"}`)
			setSelected(new Set())
			onOpenChange(false)
			onForwarded?.()
		} catch (err) {
			toast.error("Failed to forward: " + (err as Error).message)
		} finally {
			setSending(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="sm:max-w-md">
				<DialogHeader>
					<DialogTitle>Forward message</DialogTitle>
					<DialogDescription>Select up to 5 chats.</DialogDescription>
				</DialogHeader>
				<div className="max-h-[320px] overflow-y-auto">
					<BoxedList className="flex flex-col gap-1">
						{chats
							.filter((c) => c.id !== currentChatId)
							.map((c) => (
								<button
									key={c.id}
									onClick={() => toggle(c.id)}
									data-selected={selected.has(c.id)}
									className={`flex items-center gap-3 p-2 rounded-lg text-left transition-colors ${selected.has(c.id) ? "bg-primary/10" : "hover:bg-muted"}`}
								>
									<div className="w-9 h-9 rounded-full bg-primary/15 flex items-center justify-center text-sm font-bold text-primary shrink-0">
										{(c.name || c.id).charAt(0).toUpperCase()}
									</div>
									<span className="flex-1 truncate text-sm font-medium">{c.name || c.id}</span>
									<div className={`flex h-5 w-5 items-center justify-center rounded border ${selected.has(c.id) ? "bg-primary border-primary text-primary-foreground" : "border-muted-foreground/40"}`}>
										{selected.has(c.id) ? "✓" : ""}
									</div>
								</button>
							))}
					</BoxedList>
				</div>
				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
					<Button onClick={send} disabled={sending || selected.size === 0}>
						Forward ({selected.size})
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}

export function InteractiveDialog({ open, onOpenChange, chatId }: {
	open: boolean
	onOpenChange: (open: boolean) => void
	chatId: string
}) {
	const [tab, setTab] = useState<"buttons" | "list" | "carousel">("buttons")
	const [body, setBody] = useState("")
	const [footer, setFooter] = useState("")
	const [sending, setSending] = useState(false)

	// Buttons tab
	const [btnMode, setBtnMode] = useState<"quick_reply" | "cta">("quick_reply")
	const [qrButtons, setQrButtons] = useState<Array<{ id: string; text: string }>>([
		{ id: "btn_1", text: "" },
		{ id: "btn_2", text: "" },
	])
	const [ctaButtons, setCtaButtons] = useState<Array<{ type: "cta_url" | "cta_copy"; text: string; url: string; copyCode: string }>>([
		{ type: "cta_url", text: "", url: "", copyCode: "" },
	])

	// List tab
	const [listButtonText, setListButtonText] = useState("Pilih Menu")
	const [sections, setSections] = useState<InteractiveSectionMeta[]>([
		{ title: "Menu", rows: [{ id: "opt_1", title: "", description: "" }] },
	])

	// Carousel tab
	const [cards, setCards] = useState<Array<{
		title: string
		body: string
		mediaUrl: string
		mediaType: "image" | "video"
		btnText: string
		btnType: "quick_reply" | "cta_url" | "cta_copy"
		btnValue: string
	}>>([
		{ title: "", body: "", mediaUrl: "", mediaType: "image", btnText: "Pilih", btnType: "quick_reply", btnValue: "card_1" },
		{ title: "", body: "", mediaUrl: "", mediaType: "image", btnText: "Pilih", btnType: "quick_reply", btnValue: "card_2" },
	])

	const send = async () => {
		if (!body.trim()) {
			toast.error("Message body is required")
			return
		}
		setSending(true)
		try {
			if (tab === "buttons") {
				if (btnMode === "quick_reply") {
					const cleaned = qrButtons.filter((b) => b.text.trim())
					if (cleaned.length === 0) {
						toast.error("Add at least 1 quick reply button")
						setSending(false)
						return
					}
					await api.sendButtons(chatId, body.trim(), cleaned.map((b, i) => ({ id: b.id.trim() || `btn_${i + 1}`, text: b.text.trim() })), footer.trim())
				} else {
					const cleaned = ctaButtons.filter((b) => b.text.trim())
					if (cleaned.length === 0) {
						toast.error("Add at least 1 CTA button")
						setSending(false)
						return
					}
					if (cleaned.length === 1 && cleaned[0].type === "cta_url") {
						await api.sendCTAURL(chatId, body.trim(), cleaned[0].text.trim(), cleaned[0].url.trim(), footer.trim())
					} else if (cleaned.length === 1 && cleaned[0].type === "cta_copy") {
						await api.sendCTACopy(chatId, body.trim(), cleaned[0].text.trim(), cleaned[0].copyCode.trim(), footer.trim())
					} else {
						await api.sendCTA(
							chatId,
							body.trim(),
							cleaned.map((b) => ({
								type: b.type,
								text: b.text.trim(),
								url: b.type === "cta_url" ? b.url.trim() : undefined,
								copyCode: b.type === "cta_copy" ? b.copyCode.trim() : undefined,
							})),
							footer.trim()
						)
					}
				}
			} else if (tab === "list") {
				const cleanedSections = sections
					.map((s) => ({
						title: s.title?.trim() || undefined,
						rows: s.rows.filter((r) => r.title.trim()).map((r, ri) => ({
							id: r.id.trim() || `row_${ri + 1}`,
							title: r.title.trim(),
							description: r.description?.trim() || undefined,
						})),
					}))
					.filter((s) => s.rows.length > 0)
				if (cleanedSections.length === 0) {
					toast.error("Add at least 1 list row")
					setSending(false)
					return
				}
				await api.sendList(chatId, body.trim(), listButtonText.trim() || "Pilih Menu", cleanedSections, footer.trim())
			} else {
				if (cards.length < 2) {
					toast.error("Carousel requires at least 2 cards")
					setSending(false)
					return
				}
				await api.sendCarousel(
					chatId,
					body.trim(),
					cards.map((c, ci) => ({
						title: c.title.trim() || undefined,
						body: c.body.trim() || undefined,
						mediaUrl: c.mediaUrl.trim() || undefined,
						mediaType: c.mediaUrl.trim() ? c.mediaType : undefined,
						buttons: [{
							type: c.btnType,
							text: c.btnText.trim() || "Pilih",
							id: c.btnType === "quick_reply" ? (c.btnValue.trim() || `card_${ci + 1}`) : undefined,
							url: c.btnType === "cta_url" ? c.btnValue.trim() : undefined,
							copyCode: c.btnType === "cta_copy" ? c.btnValue.trim() : undefined,
						}],
					})),
					footer.trim()
				)
			}
			onOpenChange(false)
			setBody("")
			setFooter("")
		} catch (e: any) {
			toast.error(e?.message || "Failed to send interactive message")
		} finally {
			setSending(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="max-w-lg max-h-[85vh] flex flex-col">
				<DialogHeader>
					<DialogTitle>Send Interactive Message</DialogTitle>
					<DialogDescription>Buttons, List Menu, or Carousel cards (NativeFlow).</DialogDescription>
				</DialogHeader>

				<div className="flex gap-1 p-1 bg-muted rounded-lg">
					{(["buttons", "list", "carousel"] as const).map((t) => (
						<button
							key={t}
							type="button"
							onClick={() => setTab(t)}
							className={`flex-1 py-1.5 text-xs font-semibold rounded-md capitalize transition-colors ${tab === t ? "bg-background shadow-sm text-foreground" : "text-muted-foreground hover:text-foreground"}`}
						>
							{t === "list" ? "List Menu" : t}
						</button>
					))}
				</div>

				<div className="flex-1 overflow-y-auto flex flex-col gap-3 pr-1">
					<Input placeholder="Message body..." value={body} onChange={(e) => setBody(e.target.value)} />
					<Input placeholder="Footer (optional)" value={footer} onChange={(e) => setFooter(e.target.value)} />

					{tab === "buttons" && (
						<div className="flex flex-col gap-2">
							<div className="flex gap-2">
								<Button type="button" size="sm" variant={btnMode === "quick_reply" ? "default" : "outline"} onClick={() => setBtnMode("quick_reply")}>
									Quick Reply (max 10)
								</Button>
								<Button type="button" size="sm" variant={btnMode === "cta" ? "default" : "outline"} onClick={() => setBtnMode("cta")}>
									CTA URL / Copy (max 3)
								</Button>
							</div>
							{btnMode === "quick_reply" ? (
								<div className="flex flex-col gap-2">
									{qrButtons.map((b, i) => (
										<div key={i} className="flex gap-2 items-center">
											<Input
												placeholder={`Button ${i + 1} label`}
												value={b.text}
												onChange={(e) => {
													const next = [...qrButtons]
													next[i] = { ...next[i], text: e.target.value }
													setQrButtons(next)
												}}
											/>
											<Input
												placeholder="ID (optional)"
												className="w-32"
												value={b.id}
												onChange={(e) => {
													const next = [...qrButtons]
													next[i] = { ...next[i], id: e.target.value }
													setQrButtons(next)
												}}
											/>
											{qrButtons.length > 1 && (
												<Button type="button" size="icon" variant="ghost" onClick={() => setQrButtons(qrButtons.filter((_, idx) => idx !== i))}>
													<Trash2 className="h-4 w-4" />
												</Button>
											)}
										</div>
									))}
									{qrButtons.length < 10 && (
										<Button type="button" size="sm" variant="outline" onClick={() => setQrButtons([...qrButtons, { id: `btn_${qrButtons.length + 1}`, text: "" }])}>
											<Plus className="h-4 w-4 mr-1" /> Add Button
										</Button>
									)}
								</div>
							) : (
								<div className="flex flex-col gap-2">
									{ctaButtons.map((b, i) => (
										<div key={i} className="flex flex-col gap-1.5 p-2.5 rounded-lg border border-border">
											<div className="flex gap-2 items-center">
												<select
													value={b.type}
													onChange={(e) => {
														const next = [...ctaButtons]
														next[i] = { ...next[i], type: e.target.value as "cta_url" | "cta_copy" }
														setCtaButtons(next)
													}}
													className="h-9 rounded-md border border-input bg-background px-2 text-xs"
												>
													<option value="cta_url">CTA URL</option>
													<option value="cta_copy">CTA Copy</option>
												</select>
												<Input
													placeholder="Button label"
													value={b.text}
													onChange={(e) => {
														const next = [...ctaButtons]
														next[i] = { ...next[i], text: e.target.value }
														setCtaButtons(next)
													}}
												/>
												{ctaButtons.length > 1 && (
													<Button type="button" size="icon" variant="ghost" onClick={() => setCtaButtons(ctaButtons.filter((_, idx) => idx !== i))}>
														<Trash2 className="h-4 w-4" />
													</Button>
												)}
											</div>
											{b.type === "cta_url" ? (
												<Input
													placeholder="https://example.com"
													value={b.url}
													onChange={(e) => {
														const next = [...ctaButtons]
														next[i] = { ...next[i], url: e.target.value }
														setCtaButtons(next)
													}}
												/>
											) : (
												<Input
													placeholder="Copy code (e.g. 482910)"
													value={b.copyCode}
													onChange={(e) => {
														const next = [...ctaButtons]
														next[i] = { ...next[i], copyCode: e.target.value }
														setCtaButtons(next)
													}}
												/>
											)}
										</div>
									))}
									{ctaButtons.length < 3 && (
										<Button type="button" size="sm" variant="outline" onClick={() => setCtaButtons([...ctaButtons, { type: "cta_copy", text: "", url: "", copyCode: "" }])}>
											<Plus className="h-4 w-4 mr-1" /> Add CTA
										</Button>
									)}
								</div>
							)}
						</div>
					)}

					{tab === "list" && (
						<div className="flex flex-col gap-2">
							<Input placeholder="Menu button label (e.g. Pilih Menu)" value={listButtonText} onChange={(e) => setListButtonText(e.target.value)} />
							{sections.map((sec, si) => (
								<div key={si} className="p-2.5 rounded-lg border border-border flex flex-col gap-2">
									<Input
										placeholder={`Section ${si + 1} title`}
										value={sec.title || ""}
										onChange={(e) => {
											const next = [...sections]
											next[si] = { ...next[si], title: e.target.value }
											setSections(next)
										}}
									/>
									{sec.rows.map((row, ri) => (
										<div key={ri} className="flex gap-1.5 items-center">
											<Input
												placeholder="Row title"
												value={row.title}
												onChange={(e) => {
													const next = [...sections]
													next[si].rows[ri] = { ...row, title: e.target.value }
													setSections(next)
												}}
											/>
											<Input
												placeholder="Description"
												value={row.description || ""}
												onChange={(e) => {
													const next = [...sections]
													next[si].rows[ri] = { ...row, description: e.target.value }
													setSections(next)
												}}
											/>
											<Input
												placeholder="ID"
												className="w-24"
												value={row.id}
												onChange={(e) => {
													const next = [...sections]
													next[si].rows[ri] = { ...row, id: e.target.value }
													setSections(next)
												}}
											/>
										</div>
									))}
									<Button
										type="button"
										size="sm"
										variant="outline"
										onClick={() => {
											const next = [...sections]
											next[si].rows.push({ id: `opt_${si + 1}_${next[si].rows.length + 1}`, title: "", description: "" })
											setSections(next)
										}}
									>
										<Plus className="h-4 w-4 mr-1" /> Add Row
									</Button>
								</div>
							))}
						</div>
					)}

					{tab === "carousel" && (
						<div className="flex flex-col gap-2">
							{cards.map((c, ci) => (
								<div key={ci} className="p-2.5 rounded-lg border border-border flex flex-col gap-2">
									<div className="flex items-center justify-between">
										<span className="text-xs font-bold">Card {ci + 1}</span>
										{cards.length > 2 && (
											<Button type="button" size="sm" variant="ghost" onClick={() => setCards(cards.filter((_, idx) => idx !== ci))}>
												<Trash2 className="h-3.5 w-3.5" />
											</Button>
										)}
									</div>
									<Input
										placeholder="Card title"
										value={c.title}
										onChange={(e) => {
											const next = [...cards]
											next[ci] = { ...c, title: e.target.value }
											setCards(next)
										}}
									/>
									<Input
										placeholder="Card body"
										value={c.body}
										onChange={(e) => {
											const next = [...cards]
											next[ci] = { ...c, body: e.target.value }
											setCards(next)
										}}
									/>
									<Input
										placeholder="Image/Video URL or /media/... (optional)"
										value={c.mediaUrl}
										onChange={(e) => {
											const next = [...cards]
											next[ci] = { ...c, mediaUrl: e.target.value }
											setCards(next)
										}}
									/>
									<div className="flex gap-2">
										<select
											value={c.btnType}
											onChange={(e) => {
												const next = [...cards]
												next[ci] = { ...c, btnType: e.target.value as any }
												setCards(next)
											}}
											className="h-9 rounded-md border border-input bg-background px-2 text-xs"
										>
											<option value="quick_reply">Quick Reply</option>
											<option value="cta_url">CTA URL</option>
											<option value="cta_copy">CTA Copy</option>
										</select>
										<Input
											placeholder="Button text"
											value={c.btnText}
											onChange={(e) => {
												const next = [...cards]
												next[ci] = { ...c, btnText: e.target.value }
												setCards(next)
											}}
										/>
										<Input
											placeholder={c.btnType === "cta_url" ? "URL" : c.btnType === "cta_copy" ? "Code" : "ID"}
											value={c.btnValue}
											onChange={(e) => {
												const next = [...cards]
												next[ci] = { ...c, btnValue: e.target.value }
												setCards(next)
											}}
										/>
									</div>
								</div>
							))}
							{cards.length < 10 && (
								<Button
									type="button"
									size="sm"
									variant="outline"
									onClick={() => setCards([...cards, { title: "", body: "", mediaUrl: "", mediaType: "image", btnText: "Pilih", btnType: "quick_reply", btnValue: `card_${cards.length + 1}` }])}
								>
									<Plus className="h-4 w-4 mr-1" /> Add Card
								</Button>
							)}
						</div>
					)}
				</div>

				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
					<Button onClick={send} disabled={sending}>Send</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}
