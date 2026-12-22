import { useCallback, useEffect, useRef, useState } from "react"
import { Link2Off, Link as LinkIcon, Loader2, Megaphone, Network, Plus, Users } from "lucide-react"
import { toast } from "sonner"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import { BoxedList } from "@/components/ui/boxed-list"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import { api, type Community, type CommunityGroup, type NamedMember } from "@/lib/api"
import { subscribeWS } from "@/lib/ws-bus"
import { useChatStore } from "@/stores/chatStore"
import { ChatPicker, GroupDetailsEditor, InviteLinkButtons, NewGroupDialog } from "./GroupPanels"

const groupHint = (group: CommunityGroup) => {
	if (!group.joined) return "Not joined"
	return group.participantCount ? `${group.participantCount} members` : "Joined"
}

/** Groups that can still be added to a community. */
const useStandaloneGroups = () =>
	useChatStore((s) => s.chats).filter((c) => c.isGroup && !c.communityJid && !c.archived)

/** Side sheet with the groups, members and settings of one community. */
export function CommunitySheet({ communityId, onClose, onOpenGroup }: {
	communityId: string | null
	onClose: () => void
	onOpenGroup: (jid: string) => void
}) {
	const [community, setCommunity] = useState<Community | null>(null)
	const [members, setMembers] = useState<NamedMember[] | null>(null)
	const [loading, setLoading] = useState(false)
	const [newGroupOpen, setNewGroupOpen] = useState(false)
	const [addGroupOpen, setAddGroupOpen] = useState(false)
	const current = useRef(communityId)
	current.current = communityId

	const load = useCallback(async (id: string) => {
		setLoading(true)
		try {
			const fresh = await api.getCommunity(id)
			if (current.current === id) setCommunity(fresh)
		} catch (err: any) {
			if (current.current === id) toast.error("Failed to load community: " + err.message)
		} finally {
			setLoading(false)
		}
	}, [])

	useEffect(() => {
		setCommunity(null)
		setMembers(null)
		if (!communityId) return
		load(communityId)
		return subscribeWS((msg) => {
			if (msg.type === "group_updated" && msg.payload?.chatId === communityId) load(communityId)
		})
	}, [communityId, load])

	const loadMembers = async () => {
		if (!communityId || members) return
		try {
			const list = await api.getCommunityParticipants(communityId)
			if (current.current === communityId) setMembers(list || [])
		} catch (err: any) {
			toast.error("Failed to load members: " + err.message)
		}
	}

	const removeGroup = async (group: CommunityGroup) => {
		if (!community || !window.confirm(`Remove ${group.name} from this community? The group itself remains.`)) return
		try {
			setCommunity(await api.removeCommunityGroup(community.jid, group.jid))
			toast.success("Group removed from the community")
		} catch (err: any) {
			toast.error("Failed to remove group: " + err.message)
		}
	}

	const isAdmin = community?.ownRole === "admin" || community?.ownRole === "superadmin"

	return (
		<Sheet open={!!communityId} onOpenChange={(open) => !open && onClose()}>
			<SheetContent side="left" className="w-full sm:max-w-md p-0 flex flex-col gap-0 h-full bg-background border-r border-border/40 overflow-hidden">
				<SheetHeader className="p-4 border-b border-border/40 bg-muted/20 shrink-0">
					<SheetTitle className="text-lg font-bold flex items-center gap-2">
						<Network className="h-5 w-5 text-primary" /> Community info
					</SheetTitle>
				</SheetHeader>
				{!community ? (
					<div className="flex flex-1 items-center justify-center text-sm text-muted-foreground">
						{loading ? <Loader2 className="h-6 w-6 animate-spin text-primary" /> : "Community info unavailable"}
					</div>
				) : (
					<>
						<div className="p-4 space-y-4 border-b border-border/40 shrink-0">
							<div className="flex items-center gap-4">
								<Avatar className="h-14 w-14 shrink-0">
									<AvatarImage src={community.avatar || undefined} />
									<AvatarFallback className="bg-primary/10 text-primary text-xl font-bold">{community.name.charAt(0).toUpperCase()}</AvatarFallback>
								</Avatar>
								<div className="min-w-0">
									<h2 className="truncate text-base font-bold">{community.name}</h2>
									<p className="text-xs text-muted-foreground">{community.groups.length} groups</p>
								</div>
							</div>
							<GroupDetailsEditor
								id={community.jid}
								name={community.name}
								description={community.description}
								editable={isAdmin}
								onSaved={() => load(community.jid)}
							/>
							<InviteLinkButtons id={community.jid} isAdmin={isAdmin} />
						</div>

						<Tabs defaultValue="groups" onValueChange={(tab) => tab === "members" && loadMembers()} className="flex-1 flex flex-col min-h-0">
							<div className="px-4 pt-4 shrink-0">
								<TabsList className="w-full grid grid-cols-2 bg-muted/50 p-1">
									<TabsTrigger value="groups" className="text-xs">Groups</TabsTrigger>
									<TabsTrigger value="members" className="text-xs">Members</TabsTrigger>
								</TabsList>
							</div>

							<TabsContent value="groups" className="flex-1 min-h-0 mt-0 overflow-y-auto p-4 space-y-3">
								{isAdmin && (
									<div className="flex gap-2">
										<Button variant="outline" size="sm" className="flex-1" onClick={() => setNewGroupOpen(true)}>
											<Plus className="h-3.5 w-3.5" /> New group
										</Button>
										<Button variant="outline" size="sm" className="flex-1" onClick={() => setAddGroupOpen(true)}>
											<LinkIcon className="h-3.5 w-3.5" /> Add existing groups
										</Button>
									</div>
								)}
								<BoxedList className="flex flex-col space-y-1">
									{community.groups.map((group) => (
										<div key={group.jid} className="group flex items-center gap-1 rounded-lg hover:bg-muted/50">
											<button
												disabled={!group.joined}
												onClick={() => onOpenGroup(group.jid)}
												className="flex flex-1 min-w-0 items-center gap-3 p-2 text-left"
											>
												<span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-primary/10 text-primary">
													{group.isAnnouncement ? <Megaphone className="h-4 w-4" /> : <Users className="h-4 w-4" />}
												</span>
												<span className="min-w-0">
													<span className="block truncate text-sm font-medium">{group.isAnnouncement ? "Announcements" : group.name}</span>
													<span className="block text-[11px] text-muted-foreground">{groupHint(group)}</span>
												</span>
											</button>
											{isAdmin && !group.isAnnouncement && (
												<Button
													variant="ghost"
													size="icon"
													className="mr-1 h-7 w-7 text-destructive"
													title="Remove from community"
													onClick={() => removeGroup(group)}
												>
													<Link2Off className="h-3.5 w-3.5" />
												</Button>
											)}
										</div>
									))}
								</BoxedList>
							</TabsContent>

							<TabsContent value="members" className="flex-1 min-h-0 mt-0 overflow-y-auto p-4">
								{!members ? (
									<div className="flex justify-center py-12"><Loader2 className="h-6 w-6 animate-spin text-primary" /></div>
								) : (
									<>
										<p className="mb-2 text-xs font-bold uppercase tracking-wide text-muted-foreground">{members.length} members</p>
										<BoxedList className="flex flex-col space-y-1">
											{members.map((member) => {
												const name = member.name || member.jid.split("@")[0]
												return (
													<div key={member.jid} className="flex items-center gap-3 rounded-lg p-2">
														<Avatar className="h-9 w-9">
															<AvatarImage src={api.mediaURL(`/avatar/${encodeURIComponent(member.jid)}`)} />
															<AvatarFallback className="bg-primary/10 text-primary text-xs font-bold">{name.charAt(0).toUpperCase()}</AvatarFallback>
														</Avatar>
														<p className="truncate text-sm font-medium">{name}</p>
													</div>
												)
											})}
										</BoxedList>
									</>
								)}
							</TabsContent>
						</Tabs>

						<NewGroupDialog open={newGroupOpen} onOpenChange={setNewGroupOpen} communityId={community.jid} onCommunityChanged={setCommunity} />
						<AddGroupsDialog communityId={community.jid} open={addGroupOpen} onOpenChange={setAddGroupOpen} onAdded={setCommunity} />
					</>
				)}
			</SheetContent>
		</Sheet>
	)
}

function AddGroupsDialog({ communityId, open, onOpenChange, onAdded }: {
	communityId: string
	open: boolean
	onOpenChange: (open: boolean) => void
	onAdded: (community: Community) => void
}) {
	const groups = useStandaloneGroups()
	const [selected, setSelected] = useState<Set<string>>(new Set())
	const [adding, setAdding] = useState(false)

	const add = async () => {
		setAdding(true)
		const left = new Set(selected)
		for (const jid of selected) {
			try {
				onAdded(await api.addCommunityGroup(communityId, { jid }))
				left.delete(jid)
			} catch (err: any) {
				toast.error(`Failed to add ${groups.find((g) => g.id === jid)?.name || jid}: ${err.message}`)
			}
		}
		setSelected(left)
		setAdding(false)
		if (left.size === 0) {
			toast.success("Groups added to the community")
			onOpenChange(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="sm:max-w-md">
				<DialogHeader>
					<DialogTitle>Add existing groups</DialogTitle>
					<DialogDescription>You must be an admin of a group to add it to the community.</DialogDescription>
				</DialogHeader>
				<ChatPicker chats={groups} selected={selected} onChange={setSelected} empty="No groups to add" />
				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
					<Button onClick={add} disabled={adding || selected.size === 0}>
						<LinkIcon className="h-4 w-4" /> Add ({selected.size})
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}

export function NewCommunityDialog({ open, onOpenChange, onCreated }: {
	open: boolean
	onOpenChange: (open: boolean) => void
	onCreated: (jid: string) => void
}) {
	const groups = useStandaloneGroups()
	const [name, setName] = useState("")
	const [description, setDescription] = useState("")
	const [selected, setSelected] = useState<Set<string>>(new Set())
	const [creating, setCreating] = useState(false)

	const create = async () => {
		if (!name.trim()) {
			toast.error("Community name is required")
			return
		}
		setCreating(true)
		try {
			const { community, warnings } = await api.createCommunity(name.trim(), description.trim(), [...selected])
			toast.success("Community created")
			for (const warning of warnings || []) toast.error(warning)
			setName("")
			setDescription("")
			setSelected(new Set())
			onOpenChange(false)
			if (community) onCreated(community.jid)
		} catch (err: any) {
			toast.error("Failed to create community: " + err.message)
		} finally {
			setCreating(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="sm:max-w-md">
				<DialogHeader>
					<DialogTitle>New community</DialogTitle>
					<DialogDescription>An announcement group is created with it. You can add groups you are an admin of now or later.</DialogDescription>
				</DialogHeader>
				<Input placeholder="Community name" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
				<Textarea placeholder="Description (optional)" value={description} onChange={(e) => setDescription(e.target.value)} rows={2} />
				<ChatPicker chats={groups} selected={selected} onChange={setSelected} empty="No groups to add" />
				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
					<Button onClick={create} disabled={creating}>
						<Network className="h-4 w-4" /> Create ({selected.size})
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}
