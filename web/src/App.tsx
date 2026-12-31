import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Activity, Archive, Boxes, ChevronRight, CircleStop, Clock3, Code2, Copy, Database,
  ExternalLink, FileTerminal, Gauge, LayoutDashboard, ListChecks, Menu, Moon,
  Minus, Network, Play, Plus, RefreshCw, RotateCcw, Search, Server, Settings, Sparkles, Square,
  Power, Star, Terminal, Unplug, X, Zap, FolderOpen, BookmarkPlus, ScrollText,
  Layers3, Check, Tag, Save, ArrowLeft, ArrowRight, Globe2, Trash2, ChevronDown, ChevronUp, Sun, TestTube2,
  PanelLeftClose, PanelLeftOpen, RefreshCcwDot, Bot, ClipboardList, Compass, PackageCheck, Library, GitBranch, MessagesSquare, Workflow, ChartColumn } from 'lucide-react'
import { CircleAlert, Keyboard } from 'lucide-react'
import { AsksProvider } from './agentBot'
import { ChatPage, NewChatDialog } from './chat'
import { FavoriteLinks, FavoritesProvider, useFavorites } from './favorites'
import { activeAgentCount, AgentDetail, AgentHeading, agentTitle, ClaudeCodeSettings, demoScreenshotHref } from './agents'
import { AgentsPage } from './agentsPage'
import { MarketplacePage } from './marketplacePage'
import { EVENT_DEBOUNCE_MS, approvalPath, createDebounced, pendingOf, sidebarSection } from './marketplaceKit'
import { NoticeBanner } from './noticeBanner'
import { VersionBanner } from './versionBanner'
import { type Find, Keys, modKey, ShortcutsDialog } from './shortcuts'
import { askNoticePermission, loungeTarget, noticePermission, showNotice } from './notices'
import { ApprovalDialog } from './loungeApprovals'
import { LoungePage, type LoungeDraft, type WaitingItem, loungeUnread, readLoungeSeen, writeLoungeSeen } from './loungePage'
import { UndoToast } from './untrack'
import type { UndoState, UntrackFn } from './untrack'
import { approvalsToOpen, askingChats, asksOf } from './waiting'
import { WhoView } from './whoView'
import { WorkDayDialog, WorkDayView } from './workDay'
import { CreateWorkItemDialog, createTrailingThrottle, LinkWorkItemDialog, PhaseMapSetting, readWorkSprint, requestJiraRead, savedBoardQuery, SprintSettings, writeWorkSprint, workItemSuggestions, WorkBoardPage, WorkItemPage } from './workitems'
import { createSingleFlight } from './singleFlight'
import { BrandMark } from './BrandMark'
import { resolveApi } from './api'
import type { AgentShellApi } from './api/client'
import { ClientChips } from './clientChips'
import { KnownErrorChip, LessonNotes } from './lessonNotes'
import { classifiedLogLines, displayedLogText, logLineClass, splitLogLines, stripAnsi } from './logs'
import type { LogFilter } from './logs'
import { buildAssertions, describeAssertion } from './checkAssertions'
import { checkMethod, checkOwnerExists, checkOwnerLabel, checkTargetText, filterChecks, flattenHTTPRequests } from './checkCatalog'
import { AssertionRowsEditor } from './saveAsTest'
import { addWorkspaceRef, foreignMemberCount, productWorkspaces, removeWorkspaceRef, visibilityOrigin, workspaceKind } from './visibility'
import type { CheckKindFilter, CheckOwnerFilter } from './checkCatalog'
import { EnvBadge, EnvPicker, EnvironmentsPanel, emptyEnvironmentLibrary, envTone } from './environments'
import { DiskBanner } from './diskBanner'
import { HTTPHistorySetting } from './httpHistory'
import { RunRetentionSetting } from './runRetention'
import { ModalClose } from './modalClose'
import { ComposeImportDialog, ConvertDockerButton, DockerBanner, DockerContainerRows, DockerHealthBadge, DockerContainersSection, DockerNote, dockerDisplayState, dockerOverviewRows } from './dockerLauncher'
import { HTTPCollectionsPage, methodTone, StackHTTPPanel } from './httpCollections'
import { collectTags, hasAllTags, TagFilter, toggleTag } from './tags'
import type { SearchHit, SearchKind, Favorite, FavoriteKind, CheckTrigger, KnownError, LoungeSeen, LoungeSnapshot, MarketplaceInstall, MarketplaceObject, PendingApproval, AgentEvent, AgentSession, BoardItem, CheckAssertion, CheckDefinition, CheckInput, Collection, CollectionInput, CommandParameter, EnvironmentLibrary, ExpectedPort, HTTPCollection, HTTPRequest, Listener, NeededStack, PortVerification, Project, ProjectInput, PromoteRunInput, PromoteRunResult, DockerStatus, Run, RuntimeInfo, SavedCommand, Snapshot, Stack, StackInput, StackMember, StackPrerequisite, WorkAgent, WorkBoard } from './types'
import { ConnectorManaged, ConnectorPageContext, isConnectorRun } from './connectorRun'
import { FLOW_REQUEST, FlowsPage } from './flows'
import { UsagePage } from './usage'
import type { AgentRequest } from './agentRequest'
import { type AppPage, buildPath, parseLocation, projectForSlug, projectSlug, scopeSnapshot } from './workspace'
import { WorkspaceCreateDialog, WorkspaceManageDialog, WorkspacePicker } from './workspacePicker'
import { button, buttonCopied, buttonDanger, buttonDangerSubtle, buttonPrimary, buttonSmall, card, chip, cn, iconButton, iconButtonGhost, modalControl, modalCopy, modalFoot, modalIcon, modalIconDanger, modalIconSafe, modalLabel, modalScrim, modalShell, modalTitle } from './ui'
import { GraphCanvas } from './graph'
import { StackGraphPage } from './stackGraphPage'
import { isStackGateError, StackGateDialog, type StackGateRequest } from './stackGate'
import { buildStackGraph } from './stackGraph'
import { InfoTip, Panel, PageActions, PageHeader, PAGE_ACTIONS_ID, shortLine, StatCard } from './pageKit'
import { goBack, namePlace, openPlace, place, usePageScroll } from './places'
import { field, iconButtonDangerSubtle, segmentItem, segmentItemActive, segmented, tableWrap } from './ui'
import { ParameterField } from './parameterField'
import { actionName, concurrencyName, confidenceName, failureName, kindName, lifecycleName, ownerKindName, parameterTypeName, sourceName, stateLabel, stateText, strategyName, waitName } from './labels'
import { BranchBadge, mainRuns, runTitle, usesLauncherForm, WorktreeRunRows, WorktreeStartDialog, type WorktreeActions } from './worktreeRuns'

const railHidden = 'min-[881px]:group-data-[collapsed=true]/side:hidden'
const inlineAdd = 'inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent px-0 py-0.5 text-[12px] text-blue-text [&_svg]:size-[11px]'
const fieldBlock = 'mt-3 flex min-w-0 flex-col gap-1.5 [&_select]:w-full [&_small]:text-[11px] [&_small]:leading-[1.45] [&_small]:text-faint'
const fieldHeading = 'flex items-center justify-between text-[12px] text-muted'
const inlineCreate = 'mt-2.5 grid grid-cols-[1fr_1.4fr] gap-[9px] rounded-[7px] border border-line-strong bg-inset p-[11px] [&_label]:flex [&_label]:flex-col [&_label]:gap-[5px] [&_label]:text-[11px] [&_label]:text-muted [&_small]:col-span-full [&_small]:text-[11px] [&_small]:leading-[1.45] [&_small]:text-faint [&>div]:col-span-full [&>div]:flex [&>div]:justify-end [&>div]:gap-1.5 [&>strong]:col-span-full [&>strong]:text-[12px] [&>strong]:text-ink'
const inlineError = 'mt-2.5 rounded-[5px] border border-red-border bg-red-soft p-2 text-[12px] text-red-text'
const formRow = 'grid grid-cols-[1fr_130px] gap-2.5 max-[620px]:grid-cols-1'
const externalBadge = 'rounded-full border border-blue-border bg-blue-soft px-1.5 py-[3px] text-[11px] tracking-[.06em] text-blue-text uppercase not-italic whitespace-nowrap'
const detailNote = 'my-[5px] mb-[18px] flex flex-col gap-[5px] rounded-md border border-blue-border bg-blue-soft p-[11px] [&_strong]:text-[12px] [&_strong]:text-blue-text [&_span]:text-[12px] [&_span]:leading-[1.5] [&_span]:text-muted'
// Kart başlığındaki "View all →" bağlantı düğmesi: 13/18 600, mavi metin.
const textButton = 'inline-flex min-h-8 cursor-pointer items-center gap-1 border-0 bg-transparent px-1 text-[13px] font-semibold text-blue-text hover:underline [&_svg]:size-3.5'
const drawerScrim = 'drawer-scrim fixed inset-0 z-[39] border-0 bg-overlay'
const drawerShell = 'drawer fixed top-0 right-0 bottom-0 z-40 flex w-[min(455px,94vw)] flex-col border-l border-line-strong bg-surface shadow-[-20px_0_55px_var(--shadow-color)] max-[620px]:top-[7vh] max-[620px]:w-full max-[620px]:border-l-0'
const drawerHead = 'drawer-head flex min-h-[75px] items-center justify-between px-5 py-3 max-[620px]:min-h-[62px]'
const drawerBody = 'drawer-body flex-1 overflow-auto px-5 py-5 [&_h3]:mt-6 [&_h3]:mb-2.5 [&_h3]:text-[13px] [&_h3]:leading-[18px] [&_h3]:font-bold [&_h3]:text-strong'
const drawerActions = 'drawer-actions flex justify-stretch gap-2 border-t border-line bg-surface px-5 py-3.5 [&>*]:flex-1 max-[620px]:pb-[max(14px,env(safe-area-inset-bottom))]'
const tabBar = 'tabs flex gap-0.5 overflow-x-auto border-b border-line px-3'
const tabButton = 'shrink-0 cursor-pointer border-0 border-b-2 border-transparent bg-transparent px-[9px] py-3 text-[13px] text-secondary hover:text-strong'
const tabButtonActive = 'border-blue-text font-bold text-strong'
const logView = 'm-0 min-h-[420px] overflow-auto rounded-md border border-terminal-line bg-terminal p-[13px] font-mono text-[12px] leading-5 whitespace-pre-wrap text-terminal-text'
const liveTerminal = 'live-terminal m-0 min-h-[520px] flex-1 overflow-auto border-0 bg-terminal px-[18px] py-[17px] font-mono text-[12px] leading-5 whitespace-pre text-terminal-text [tab-size:2] max-[620px]:min-h-[360px] max-[620px]:p-[13px]'
const memberLogView = 'member-log-view m-0 max-h-[148px] min-h-[72px] overflow-auto border-0 bg-transparent p-0 font-mono text-[12px] leading-[1.55] whitespace-pre-wrap text-terminal-text'
const chipsRow = 'flex min-h-[22px] flex-wrap gap-1.5 [&_button]:cursor-pointer [&_button]:rounded-xl [&_button]:border [&_button]:border-line [&_button]:bg-chip [&_button]:px-[7px] [&_button]:py-1 [&_button]:font-[inherit] [&_button]:text-[12px] [&_button]:text-muted [&_button:hover]:border-green-border [&_button:hover]:bg-green-soft [&_button:hover]:text-green-strong'
const checkRequest = 'p-3.5 [&_.mb-5]:mb-4 [&_.mb-5]:grid-cols-[100px_minmax(0,1fr)] max-[620px]:[&_.mb-5]:grid-cols-1 max-[620px]:[&_.mb-5]:gap-[5px] [&_dd]:whitespace-pre-wrap [&>.inline-flex]:ml-[100px] max-[620px]:[&>.inline-flex]:ml-0'
const checkNote = 'flex items-center gap-[7px] rounded-lg border border-green-border bg-green-soft px-2.5 py-[9px] text-[12px] text-green-strong [&_svg]:size-[13px]'
const checkResponse = 'p-3.5 [&_pre]:min-h-[300px]'
const checkEditor = 'grid gap-3 p-3.5 [&_label]:flex [&_label]:min-w-0 [&_label]:flex-col [&_label]:gap-1.5 [&_label]:text-[11px] [&_label]:text-muted [&_input]:h-9 [&_input]:w-full [&_input]:rounded-md [&_input]:border [&_input]:border-line-strong [&_input]:bg-inset [&_input]:px-[9px] [&_input]:font-mono [&_input]:text-[13px] [&_input]:leading-[1.5] [&_input]:text-strong [&_input]:outline-none [&_input:focus]:border-blue [&_select]:h-9 [&_select]:w-full [&_select]:rounded-md [&_select]:border [&_select]:border-line-strong [&_select]:bg-inset [&_select]:px-[9px] [&_select]:font-mono [&_select]:text-[13px] [&_select]:text-strong [&_select]:outline-none [&_select:focus]:border-blue [&_textarea]:min-h-[62px] [&_textarea]:w-full [&_textarea]:resize-y [&_textarea]:rounded-md [&_textarea]:border [&_textarea]:border-line-strong [&_textarea]:bg-inset [&_textarea]:px-[9px] [&_textarea]:py-2 [&_textarea]:font-mono [&_textarea]:text-[13px] [&_textarea]:leading-[1.5] [&_textarea]:text-strong [&_textarea]:outline-none [&_textarea:focus]:border-blue [&_footer]:mt-0.5 [&_footer]:grid [&_footer]:grid-cols-[auto_1fr_auto_auto_auto] [&_footer]:items-center [&_footer]:gap-[7px] [&_footer]:border-t [&_footer]:border-line [&_footer]:pt-[13px] max-[620px]:[&_footer]:grid-cols-2 max-[620px]:[&_footer>span]:hidden'
const checkEditorNote = 'flex flex-col items-start gap-1 rounded-lg border border-green-border bg-green-soft px-2.5 py-[9px] text-[12px] text-green-strong [&_strong]:text-[12px] [&_span]:text-[11px] [&_span]:leading-[1.45] [&_span]:text-muted'
const checkHttpTarget = 'grid grid-cols-[92px_minmax(0,1fr)_90px] gap-2 max-[620px]:grid-cols-1'
const checkDeleteConfirm = 'grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-[7px] rounded-lg border border-red-border bg-red-soft p-[9px] [&_span]:text-[11px] [&_span]:leading-[1.45] [&_span]:text-red-text max-[620px]:grid-cols-2 max-[620px]:[&_span]:col-span-full'
const orchestrationIntro = 'flex flex-col gap-[5px] rounded-lg border border-green-border bg-green-soft px-[13px] py-3 [&_strong]:text-[11px] [&_strong]:text-green-strong [&_span]:text-[12px] [&_span]:leading-[1.55] [&_span]:text-secondary'
const orchestrationOptions = 'grid grid-cols-2 gap-2.5 [&_label]:flex [&_label]:flex-col [&_label]:gap-1.5 [&_label]:text-[12px] [&_label]:text-muted [&_select]:h-9 [&_select]:w-full [&_select]:min-w-0 [&_select]:rounded-md [&_select]:border [&_select]:border-line [&_select]:bg-control [&_select]:px-[9px] [&_select]:text-[13px] [&_select]:text-strong'
const stackPrereqs = 'm-0 flex flex-col gap-2.5 rounded-lg border border-line bg-surface p-3 [&_legend]:px-1.5 [&_legend]:text-[11px] [&_legend]:font-bold [&_legend]:text-strong [&>span]:text-[12px] [&>span]:leading-[1.55] [&>span]:text-secondary'
const dependencyOptions = 'flex flex-wrap gap-1.5 [&_label]:flex [&_label]:cursor-pointer [&_label]:items-center [&_label]:gap-1.5 [&_label]:rounded-[5px] [&_label]:border [&_label]:border-line [&_label]:bg-chip [&_label]:px-2 [&_label]:py-1.5 [&_label]:text-[11px] [&_label]:text-secondary [&_label:has(input:checked)]:border-purple-border [&_label:has(input:checked)]:bg-purple-soft [&_label:has(input:checked)]:text-purple-text [&_small]:text-[11px] [&_small]:text-faint'
const prereqTimeout = 'flex flex-col gap-1.5 text-[12px] text-muted [&_input]:h-9 [&_input]:rounded-md [&_input]:border [&_input]:border-line [&_input]:bg-control [&_input]:px-[9px] [&_input]:text-[13px] [&_input]:text-strong'
const memberPosition = 'inline-flex h-[22px] min-w-[22px] px-1.5 items-center justify-center rounded-full border border-green-border bg-green-soft font-mono text-[12px] text-green-strong'
const memberCondition = 'mt-3 grid grid-cols-[minmax(0,1.4fr)_minmax(100px,0.6fr)] gap-2.5 [&_label]:flex [&_label]:flex-col [&_label]:gap-1.5 [&_label]:text-[12px] [&_label]:text-muted [&_select]:h-9 [&_select]:w-full [&_select]:min-w-0 [&_select]:rounded-md [&_select]:border [&_select]:border-line [&_select]:bg-control [&_select]:px-[9px] [&_select]:text-[13px] [&_select]:text-strong [&_input]:h-9 [&_input]:w-full [&_input]:rounded-md [&_input]:border [&_input]:border-line [&_input]:bg-control [&_input]:px-[9px] [&_input]:text-[13px] [&_input]:text-strong'
const orchestrationMember = 'orchestration-member rounded-lg border border-line bg-surface p-3 [&_header]:grid [&_header]:grid-cols-[auto_minmax(0,1fr)_auto] [&_header]:items-start [&_header]:gap-2.5 [&_header>div:nth-child(2)]:flex [&_header>div:nth-child(2)]:min-w-0 [&_header>div:nth-child(2)]:flex-col [&_header>div:nth-child(2)]:gap-1.5 [&_header_strong]:text-[11px] [&_header_code]:truncate [&_header_code]:font-mono [&_header_code]:text-[11px] [&_header_code]:text-secondary [&_header>div:last-child]:flex [&_header>div:last-child]:gap-[5px] [&_header_button]:size-7 [&_header_button]:min-h-7 [&_header_button]:p-0 [&_fieldset]:m-0 [&_fieldset]:mt-3 [&_fieldset]:border-0 [&_fieldset]:border-t [&_fieldset]:border-line [&_fieldset]:pt-2.5 [&_legend]:pr-[7px] [&_legend]:text-[12px] [&_legend]:text-muted'
const stackLogHeading = 'mb-2.5 flex items-center justify-between [&_h3]:m-0 [&_h3]:mb-1 [&_small]:text-[12px] [&_small]:text-faint [&>span]:flex [&>span]:items-center [&>span]:gap-[5px] [&>span]:text-[11px] [&>span]:text-muted [&>span_svg]:size-3 [&>span_svg]:animate-spin'
const stackLogMembers = 'mb-3.5 grid grid-cols-[repeat(auto-fit,minmax(155px,1fr))] overflow-hidden rounded-lg border border-line max-[620px]:grid-cols-1'
const stackLogMember = 'flex min-w-0 cursor-pointer items-center justify-between border-0 border-b-2 border-transparent bg-surface p-[11px] text-left text-inherit hover:bg-hover [&>span:first-child]:flex [&>span:first-child]:min-w-0 [&>span:first-child]:flex-col [&>span:first-child]:gap-1 [&_strong]:truncate [&_strong]:text-[13px] [&_small]:text-[12px] [&_small]:text-faint'
const stackLogMemberOn = 'border-accent bg-green-soft'
const stackMemberHeading = 'mt-[25px] mb-2.5 flex items-end justify-between [&_h3]:m-0 [&_h3]:mb-1 [&_small]:text-[12px] [&_small]:text-faint'
const stackMemberPicker = 'flex flex-col gap-2'
const stackMemberBlock = 'overflow-hidden rounded-lg border border-line bg-surface'
const stackMemberRow = 'grid min-h-[88px] cursor-pointer grid-cols-[minmax(0,1fr)_minmax(148px,auto)] items-stretch bg-surface hover:bg-hover max-[620px]:grid-cols-1'
const stackMemberSelect = 'grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-[11px] px-[13px] py-3 [&_label]:flex [&_label]:cursor-pointer [&_label]:items-center [&>span:nth-child(2)]:flex [&>span:nth-child(2)]:min-w-0 [&>span:nth-child(2)]:flex-col [&>span:nth-child(2)]:gap-[5px] [&_strong]:text-[13px] [&_code]:truncate [&_code]:font-mono [&_code]:text-[12px] [&_code]:text-ink [&_small]:truncate [&_small]:text-[12px] [&_small]:text-faint'
const stackMemberToggle = 'flex text-muted [&_svg]:size-4'
const stackMemberState = 'flex min-w-0 flex-col items-end justify-center gap-[7px] border-l border-line-soft px-3 py-2.5 max-[620px]:items-start max-[620px]:border-t max-[620px]:border-l-0 [&>span]:flex [&>span]:flex-wrap [&>span]:items-center [&>span]:gap-1.5 [&_small]:max-w-[180px] [&_small]:text-right [&_button]:min-h-[29px]'
const stackMemberActions = 'flex flex-wrap justify-end gap-1.5'
const stackExtras = 'm-0 grid min-w-0 gap-2 rounded-lg border border-dashed border-line bg-surface px-[11px] pt-2.5 pb-[11px] [&_legend]:px-1.5 [&_legend]:text-[11px] [&_legend]:font-bold [&_legend]:text-strong [&>span]:text-[12px] [&>span]:text-muted'
const stackExtraRow = 'grid grid-cols-[minmax(88px,140px)_minmax(0,1fr)] items-center gap-2 [&_code]:truncate [&_code]:rounded-md [&_code]:border [&_code]:border-line [&_code]:bg-inset [&_code]:px-2 [&_code]:py-[7px] [&_code]:font-mono [&_code]:text-[12px] [&_code]:leading-none [&_code]:text-secondary [&_input]:min-h-8 [&_input]:w-full [&_input]:rounded-md [&_input]:border [&_input]:border-line [&_input]:bg-inset [&_input]:px-[9px] [&_input]:font-mono [&_input]:text-[13px] [&_input]:leading-[1.4] [&_input]:text-strong [&_input]:outline-none [&_input:focus]:border-blue'
const stackExtrasAdd = 'grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 [&_input]:min-h-8 [&_input]:w-full [&_input]:rounded-md [&_input]:border [&_input]:border-line [&_input]:bg-inset [&_input]:px-[9px] [&_input]:font-mono [&_input]:text-[13px] [&_input]:leading-[1.4] [&_input]:text-strong [&_input]:outline-none [&_input:focus]:border-blue'
const parameterSchema = 'grid gap-[7px] [&>div]:grid [&>div]:grid-cols-[42px_1fr] [&>div]:items-center [&>div]:gap-x-2 [&>div]:gap-y-[3px] [&>div]:rounded-[7px] [&>div]:border [&>div]:border-line [&>div]:bg-subtle [&>div]:p-[9px] [&_span]:row-span-2 [&_span]:rounded [&_span]:bg-hover [&_span]:px-[5px] [&_span]:py-[5px] [&_span]:text-center [&_span]:font-mono [&_span]:text-[11px] [&_span]:text-secondary [&_strong]:text-[12px] [&_small]:text-[11px] [&_small]:text-faint [&_p]:col-start-2 [&_p]:mt-0.5 [&_p]:mb-0 [&_p]:text-[12px] [&_p]:text-muted'
const stackCommandPicker = 'mt-4 max-h-[245px] overflow-auto rounded-lg border border-line p-2 [&_legend]:px-[5px] [&_legend]:text-[12px] [&_legend]:text-muted [&>label]:grid [&>label]:cursor-pointer [&>label]:grid-cols-[auto_minmax(0,1fr)] [&>label]:items-center [&>label]:gap-[9px] [&>label]:border-b [&>label]:border-line [&>label]:px-1 [&>label]:py-[9px] [&>label:last-of-type]:border-b-0 [&>label>span]:flex [&>label>span]:flex-col [&>label>span]:gap-1 [&_strong]:text-[12px] [&_strong]:text-strong [&_small]:text-[11px] [&_small]:text-faint [&>p]:m-2 [&>p]:text-[11px] [&>p]:text-faint'
const envContext = 'mb-4 grid gap-3 rounded-[10px] border border-line border-l-[3px] bg-subtle px-[13px] pt-3 pb-[13px]'
const stackEnvBar = 'stack-env-bar flex items-center justify-between gap-2.5 rounded-[10px] border border-line border-l-[3px] bg-subtle px-2.5 py-2'
const portNote = 'mt-2 text-[12px] leading-[1.5] text-faint'

const statusTone = (label: string) =>
  ['running', 'ready', 'listening', 'completed', 'connected', 'external_verified'].includes(label) ? 'text-green'
  : ['failed', 'killed', 'unhealthy'].includes(label) ? 'text-red'
  : ['starting', 'stopping', 'waiting', 'checking', 'partial', 'degraded', 'restarting'].includes(label) ? 'text-amber-text'
  : label === 'external' || label === 'started_unverified' ? 'text-blue-text'
  : 'text-secondary'

const connectionDot = (status: string) => status === 'running' ? 'bg-accent shadow-[0_0_9px_var(--green-glow)]' : status === 'stopping' ? 'bg-amber shadow-[0_0_9px_var(--amber-glow)]' : status === 'stopped' ? 'bg-red' : 'bg-faint'

const runDot = (status?: string) => status === 'running' ? 'bg-accent shadow-[0_0_8px_var(--green-glow)]' : status === 'starting' ? 'bg-amber' : status === 'failed' ? 'bg-red' : 'bg-faint'

const stackEdge = (status?: string) => status === 'running' ? 'border-l-green' : status === 'partial' ? 'border-l-amber' : status === 'stopped' ? 'border-l-line' : 'border-l-line-strong'

const envEdge = (tone: string) => tone === 'prod' ? 'border-l-red' : tone === 'stage' ? 'border-l-blue' : tone === 'test' ? 'border-l-purple' : tone === 'custom' ? 'border-l-amber' : 'border-l-green'

const portTone = (status: string) => {
  if (status === 'verified') return 'border-green-border text-green-strong'
  if (status === 'pending' || status === 'stopped-reopened' || status === 'unattributed-open') return 'border-amber-border text-amber-text'
  if (status === 'preexisting' || status === 'unverified') return 'border-line-strong text-secondary'
  if (status === 'unavailable' || status === 'still_listening' || status === 'verified-closed') return 'border-red-border text-red-text'
  if (status === 'stopped') return 'text-muted'
  return ''
}

const sourceTone = (source?: string) => ['ai', 'cursor', 'claude-code', 'mcp-bridge'].includes(sourceClass(source)) ? 'border-blue-border bg-blue-soft text-blue-text' : ''

type Page = AppPage
type DetailTab = 'Overview' | 'Logs' | 'Processes' | 'Ports' | 'Details' | 'Checks & Tests'
type CommandDetailTab = 'Overview' | 'Runs' | 'Logs' | 'Script' | 'Checks & Tests'
type StackDetailTab = 'Overview' | 'Logs' | 'HTTP' | 'Checks & Tests'
// Sekme adları anahtardır (durum ve data-testid); ekranda TAB_LABELS yazılır.
const TAB_LABELS: Record<DetailTab | CommandDetailTab | StackDetailTab, string> = { Overview: 'Genel bakış', Logs: 'Günlükler', Processes: 'Süreçler', Ports: 'Portlar', Details: 'Ayrıntılar', Runs: 'Çalıştırmalar', Script: 'Betik', HTTP: 'HTTP', 'Checks & Tests': 'Testler' }
type DeleteTarget = { type: 'command'; item: SavedCommand } | { type: 'stack'; item: Stack }
type Theme = 'light' | 'dark'
type CheckDetailView = 'request' | 'response' | 'edit'
type ParameterRequest = { title: string; commands: SavedCommand[]; submit: (values: Record<string, Record<string, string>>) => void }
type PrerequisiteRequest = { stack: Stack; action: 'start' | 'restart'; commandIDs?: string[]; parameters?: Record<string, Record<string, string>>; needed: NeededStack[]; confirm: () => void }
type CheckDraft = { name: string; description: string; kind: 'http' | 'command'; commandID: string; method: NonNullable<CheckDefinition['http_method']>; url: string; scope: 'local' | 'remote'; headers: string; body: string; expectedStatus: string; bodyContains: string; assertions: CheckAssertion[]; timeoutMS: string; trigger: CheckTrigger ; tags: string }

const isPrerequisiteError = (error: unknown): error is Error & { status?: number; needed_stacks?: NeededStack[] } =>
	error instanceof Error && (error as Error & { status?: number }).status === 409 && Array.isArray((error as Error & { needed_stacks?: NeededStack[] }).needed_stacks)

const empty: Snapshot = { summary: { running: 0, ports: 0, failed: 0, commands: 0 }, runs: [], ports: [], history: [], commands: [], stacks: [], projects: [], collections: [], checks: [], http_collections: [], http_folders: [] }
const running = (status?: string) => status === 'running' || status === 'starting' || status === 'stopping'
const externalDisplayState = (lifecycleMode?: string, observedState?: string, status?: string, canStop?: boolean) => {
	if (lifecycleMode !== 'external') return status ?? 'stopped'
	if (status === 'failed') return 'failed'
	if (observedState === 'unknown' && canStop) return 'started_unverified'
	if (observedState) return observedState
	if (status === 'starting' || status === 'stopping') return 'checking'
	if (status === 'stopped') return 'stopped'
	return 'unknown'
}
const commandDisplayState = (command: SavedCommand) => command.driver === 'docker' ? dockerDisplayState(command) : externalDisplayState(command.lifecycle_mode, command.observed_state, command.status, command.can_stop)
const memberDisplayState = (member: StackMember, command?: SavedCommand) => command?.driver === 'docker' ? dockerDisplayState({ ...command, status: member.status ?? command.status }) : externalDisplayState(member.lifecycle_mode ?? command?.lifecycle_mode, member.observed_state ?? command?.observed_state, member.status ?? command?.status, member.can_stop ?? command?.can_stop)
const humanBytes = (bytes = 0) => bytes ? bytes > 1_000_000_000 ? `${(bytes / 1_000_000_000).toFixed(1)} GB` : `${Math.round(bytes / 1_000_000)} MB` : '—'
const duration = (date?: string, ended?: string | null) => {
  if (!date) return '—'
  const seconds = Math.max(0, Math.round(((ended ? new Date(ended).getTime() : Date.now()) - new Date(date).getTime()) / 1000))
  if (seconds < 60) return `${seconds} sn`
  if (seconds < 3600) return `${Math.floor(seconds / 60)} dk ${seconds % 60} sn`
  return `${Math.floor(seconds / 3600)} sa ${Math.floor((seconds % 3600) / 60)} dk`
}
const time = (date?: string) => date ? new Intl.DateTimeFormat('tr-TR', { hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(new Date(date)) : '—'
const httpPort = (port: Listener) => ['http', 'https'].includes((port.protocol ?? '').toLowerCase())
const address = (port: Listener) => `${port.protocol ?? 'tcp'}://${port.address && port.address !== '0.0.0.0' ? port.address : 'localhost'}:${port.port}`
const outputTail = (content: string, count = 2) => splitLogLines(content).map(stripAnsi).filter(line => line.trim()).slice(-count).join('\n')
const sourceClass = (source?: string) => (source ?? 'user').toLowerCase().replace(/[^a-z0-9_-]+/g, '-')
const mcpSourceLabel = (source?: string) => {
	if (!source) return ''
	const normalized = source.toLowerCase()
	if (normalized === 'ai') return 'AI başlattı'
	return ['user', 'cli', 'catalog', 'check', 'system'].includes(normalized) ? '' : source
}
const triggerLabel = (trigger?: CheckTrigger) => trigger === 'before_start' ? 'Yığın başlamadan önce; test geçmeden yığın başlamaz' : trigger === 'after_ready' ? 'Yığın hazır olunca otomatik' : 'Yalnız elle'
const checkDraft = (check: CheckDefinition): CheckDraft => ({ name: check.name, description: check.description ?? '', kind: check.kind, commandID: check.command_id ?? '', method: check.http_method ?? 'GET', url: check.http_url ?? '', scope: check.http_scope ?? 'local', headers: JSON.stringify(check.http_headers ?? {}, null, 2), body: check.http_body ?? '', expectedStatus: (check.expected_status ?? []).join(', '), bodyContains: check.body_contains ?? '', assertions: (check.assertions ?? []).map(item => ({ ...item })), timeoutMS: String(check.timeout_ms ?? (check.kind === 'http' ? 10000 : 300000)), trigger: check.trigger ?? 'manual', tags: (check.tags ?? []).join(', ') })
const checkInput = (selected: CheckDefinition, draft: CheckDraft, createdBy?: string): CheckInput => {
  let headers: Record<string, string> = {}
  if (draft.kind === 'http' && draft.headers.trim()) {
    let parsed: unknown
    try { parsed = JSON.parse(draft.headers) as unknown }
    catch { throw new Error('Başlıklar geçerli JSON olmalı.') }
    if (!parsed || Array.isArray(parsed) || typeof parsed !== 'object' || Object.values(parsed).some(value => typeof value !== 'string')) throw new Error('Başlıklar, değerleri metin olan bir JSON nesnesi olmalı.')
    headers = parsed as Record<string, string>
  }
  const expected = draft.expectedStatus.split(',').map(value => value.trim()).filter(Boolean).map(Number)
  if (expected.some(value => !Number.isInteger(value) || value < 100 || value > 599)) throw new Error('Beklenen durum, virgülle ayrılmış 100-599 arası HTTP durum kodları olmalı.')
  const timeout = Number(draft.timeoutMS)
  if (!Number.isInteger(timeout)) throw new Error('Zaman aşımı milisaniye cinsinden tam sayı olmalı.')
  const common = { owner_type: selected.owner_type, owner_id: selected.owner_id, name: draft.name.trim(), description: draft.description.trim(), kind: draft.kind, timeout_ms: timeout, trigger: draft.trigger, tags: draft.tags.split(',').map(value => value.trim()).filter(Boolean), ...(createdBy ? { created_by: createdBy } : {}) }
  if (draft.kind !== 'http') return { ...common, command_id: draft.commandID }
  const assertions = buildAssertions(draft.assertions)
  // Bağlı check'te yöntem, URL, başlık ve gövde kayıtlı istekten gelir; bunlar tanıma yazılmaz.
  if (selected.http_request_id) return { ...common, http_request_id: selected.http_request_id, expected_status: expected, body_contains: draft.bodyContains, assertions }
  return { ...common, http_method: draft.method, http_url: draft.url.trim(), http_scope: draft.scope, http_headers: headers, http_body: draft.body, expected_status: expected, body_contains: draft.bodyContains, assertions }
}
function LogFilterControls({ value, setValue, errors, className }: { value: LogFilter; setValue: (value: LogFilter) => void; errors: number; className?: string }) {
  const filterButton = 'min-h-7 cursor-pointer rounded-[5px] border border-line bg-table px-[9px] text-[11px] font-semibold text-secondary hover:bg-hover'
  return <div className={cn('log-filter flex items-center gap-1', className)} role="group" aria-label="Günlük satırlarını süz"><button aria-pressed={value === 'all'} className={cn(filterButton, value === 'all' && 'border-line-strong bg-chip font-bold text-strong')} onClick={() => setValue('all')}>Tümü</button><button data-testid="log-filter-errors" aria-pressed={value === 'errors'} className={cn(filterButton, value === 'errors' && 'border-red-border bg-red-soft font-bold text-red-text')} onClick={() => setValue('errors')}>Hatalar / stderr <span className="ml-1 rounded-[9px] bg-[color-mix(in_srgb,currentColor_12%,transparent)] px-[5px] py-px">{errors}</span></button></div>
}

function LogOutput({ content, stderr = '', filter = 'all', testId, className = logView, elementRef }: { content: string; stderr?: string; filter?: LogFilter; testId: string; className?: string; elementRef?: React.Ref<HTMLPreElement> }) {
  const lines = classifiedLogLines(content, stderr)
  const visible = filter === 'errors' ? lines.filter(line => line.error) : lines
  return <pre ref={elementRef} className={className} data-testid={testId}>{visible.length ? visible.map(item => <span key={item.index} className={logLineClass(item.severity)}>{item.line || ' '}{'\n'}</span>) : <span className="log-filter-empty text-terminal-muted">$ son 300 satırda hata ya da stderr satırı yok</span>}</pre>
}

function Status({ value, className }: { value?: string | null; className?: string }) {
  const label = typeof value === 'string' && value.trim() && value !== 'null' ? value : 'unknown'
  return <span className={cn('inline-flex items-center gap-1.5 text-[12px]', statusTone(label), className)}><i className="size-1.5 rounded-full bg-current" />{stateLabel(label)}</span>
}

function IconButton({ label, children, onClick, danger, ghost, disabled, testId, pressed, className = '' }: { label: string; children: React.ReactNode; ghost?: boolean; onClick?: (event: React.MouseEvent<HTMLButtonElement>) => void; danger?: boolean; disabled?: boolean; testId?: string; pressed?: boolean; className?: string }) {
  return <button data-testid={testId} className={cn(ghost ? iconButtonGhost : iconButton, danger && buttonDanger, className)} aria-label={label} aria-pressed={pressed} title={label} onClick={onClick} disabled={disabled}>{children}</button>
}

function CopyButton({ text, label = 'Kopyala', testId, compact, named, small }: { text: string; label?: string; testId?: string; compact?: boolean; named?: boolean; small?: boolean }) {
  const [copied, setCopied] = useState(false)
  useEffect(() => { setCopied(false) }, [text])
  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(false), 1400)
    return () => window.clearTimeout(timer)
  }, [copied])
  const caption = copied ? 'Kopyalandı' : label
  const copy = (event: React.MouseEvent<HTMLButtonElement>) => {
    event.stopPropagation()
    if (!text) return
    void navigator.clipboard?.writeText(text).then(() => setCopied(true)).catch(() => undefined)
  }
  if (named) {
    return <button type="button" data-testid={testId} className={cn(button, buttonSmall, 'shrink-0', small && 'min-h-7 px-2 text-[12px] [&_svg]:size-3', copied && buttonCopied)} aria-label={caption} title={caption} disabled={!text} onClick={copy}>{copied ? <Check /> : <Copy />}{copied ? 'Kopyalandı' : 'Kopyala'}</button>
  }
  return <IconButton ghost className={cn(copied && 'text-green-strong', compact && 'size-6')} label={caption} testId={testId} disabled={!text} onClick={copy}>{copied ? <Check /> : <Copy />}</IconButton>
}

function OutputPreviewBlock({ content, state, testId, onOpen }: { content: string; state: 'loading' | 'ready' | 'empty' | 'error'; testId: string; onOpen: () => void }) {
  const body = state === 'loading' ? 'Son çıktı yükleniyor…' : state === 'ready' ? content : state === 'error' ? 'Son çıktı yüklenemedi.' : 'Bu çalıştırma çıktı üretmedi.'
  return <div className="flex min-w-0 flex-col gap-2">
    <button type="button" className="flex w-full min-w-0 cursor-pointer rounded-[7px] border border-terminal-line bg-terminal px-[11px] py-2.5 text-left text-terminal-text hover:border-green-border" data-testid={testId} onClick={onOpen}><code className="line-clamp-2 font-mono text-[12px] leading-[19px] whitespace-pre-wrap [overflow-wrap:anywhere]">{body}</code></button>
    <div className="flex items-center justify-between gap-2"><button type="button" className="inline-flex cursor-pointer items-center gap-[5px] border-0 bg-transparent p-0 font-sans text-[11px] font-semibold text-green-strong hover:underline [&_svg]:size-[11px]" onClick={onOpen}><ScrollText /> Tüm günlükleri aç</button><CopyButton named small text={state === 'ready' ? content : ''} label="Çıktıyı kopyala" testId={`copy-${testId}`} /></div>
  </div>
}

function MemberLogCard({ api, commandID, runID, live, onOpen, onClose, testId }: { api: AgentShellApi; commandID: string; runID?: string; live: boolean; onOpen: () => void; onClose: () => void; testId: string }) {
	const [content, setContent] = useState('')
	const [stderr, setStderr] = useState('')
	const [state, setState] = useState<'loading' | 'ready' | 'empty' | 'error'>('loading')
	const terminal = useRef<HTMLPreElement>(null)
	useEffect(() => {
		let cancelled = false
		const load = async () => {
			try {
				let id = runID
				if (!id) {
					const runs = mainRuns(await api.getCommandRuns(commandID))
					id = runs[0]?.id
				}
				if (!id) {
					if (!cancelled) { setState('empty'); setContent(''); setStderr('') }
					return
				}
				const [result, errorResult] = await Promise.all([api.getLogs(id, 'combined', 16), api.getLogs(id, 'stderr', 16).catch(() => ({ content: '' }))])
				if (cancelled) return
				setContent(result.content)
				setStderr(errorResult.content)
				setState(result.content.trim() ? 'ready' : 'empty')
			} catch {
				if (!cancelled) setState('error')
			}
		}
		void load()
		const timer = window.setInterval(load, live || !runID ? 1200 : 4000)
		return () => { cancelled = true; window.clearInterval(timer) }
	}, [api, commandID, runID, live])
	useEffect(() => {
		if (terminal.current) terminal.current.scrollTop = terminal.current.scrollHeight
	}, [content, stderr])
	return <div className="grid gap-2 border-t border-terminal-line bg-terminal px-2.5 pt-2 pb-2.5">
		<header className="flex items-center gap-2">
			<span className={cn('inline-flex items-center gap-[5px] text-[11px] tracking-[.04em] uppercase [&_i]:size-1.5 [&_i]:rounded-full [&_i]:bg-current', live ? 'text-terminal-green' : 'text-terminal-muted')}><i />{live ? 'Canlı' : 'Son çıktı'}</span>
			<small className="flex-1 text-[11px] text-terminal-muted">Son satırlar · Genel bakış</small>
			<button type="button" className={cn(textButton, 'text-[11px] text-terminal-green')} onClick={onOpen}><ScrollText /> Tüm günlükler</button>
			<IconButton className="!size-[26px] !min-h-[26px] !border-terminal-line !bg-transparent !text-terminal-muted" label="Günlükleri gizle" onClick={onClose}><ChevronUp /></IconButton>
		</header>
		{state === 'error' ? <pre className={memberLogView} data-testid={testId}>Günlükler yüklenemedi.</pre>
			: state === 'empty' && !content ? <pre className={memberLogView} data-testid={testId}>{live ? 'İlk satırlar bekleniyor…' : 'Henüz çıktı yok.'}</pre>
			: state === 'loading' && !content ? <pre className={memberLogView} data-testid={testId}>Çıktı bekleniyor…</pre>
			: <LogOutput content={content} stderr={stderr} testId={testId} className={memberLogView} elementRef={terminal} />}
	</div>
}

const SIDEBAR_PIN_KEY = 'agentshell.sidebar.pinned'

// Pencereyi arka plan örtüsüyle aynı yoldan kapatır: her pencerenin örtüsü kendinden hemen önce çizilir.
const NARROW_QUERY = '(max-width: 1100px)'

function useNarrowViewport() {
  const [narrow, setNarrow] = useState(() => typeof window.matchMedia === 'function' && window.matchMedia(NARROW_QUERY).matches)
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return
    const query = window.matchMedia(NARROW_QUERY)
    const update = () => setNarrow(query.matches)
    query.addEventListener('change', update)
    return () => query.removeEventListener('change', update)
  }, [])
  return narrow
}

function readSidebarPinned(): boolean {
  try {
    const raw = localStorage.getItem(SIDEBAR_PIN_KEY)
    if (raw == null) return true
    return raw !== 'false'
  } catch {
    return true
  }
}

function writeSidebarPinned(pinned: boolean) {
  try { localStorage.setItem(SIDEBAR_PIN_KEY, String(pinned)) } catch { /* ignore quota / private mode */ }
}

// NAV_GROUPS kenar çubuğundaki ve kısayol listesindeki sayfalardır.
const NAV_GROUPS: { id: string; label: string; links: [Page, string, React.ReactNode][] }[] = [
  { id: 'Work', label: 'İş', links: [['dashboard', 'Ana sayfa', <LayoutDashboard />], ['lounge', 'Meydan', <MessagesSquare />], ['work-items', 'Maddeler', <ClipboardList />], ['agents', 'Ajanlar', <Bot />], ['flows', 'Akışlar', <Workflow />], ['usage', 'Kullanım', <ChartColumn />]] },
  { id: 'Environment', label: 'Ortam', links: [['services', 'Servisler', <Server />], ['tasks', 'Görevler', <ListChecks />], ['stacks', 'Yığınlar', <Boxes />], ['tests', 'Testler', <TestTube2 />], ['http', 'HTTP', <Globe2 />], ['runs', 'Çalıştırmalar', <Activity />], ['ports', 'Portlar', <Network />]] },
]

const CLOSED_GROUPS_KEY = 'agentshell.sidebar.closed-groups'
const readClosedGroups = (): string[] => { try { return JSON.parse(localStorage.getItem(CLOSED_GROUPS_KEY) ?? '[]') as string[] } catch { return [] } }

// NavHeading menü bölümünün başlığıdır; basınca bölüm kapanır ya da açılır. Kapalı bölümde yalnız bulunulan sayfa ve bekleyen bir şeyi olan bağlantı görünür.
function NavHeading({ label, className, open, onToggle }: { label: string; className: string; open: boolean; onToggle: () => void }) {
  return <button type="button" aria-expanded={open} title={open ? 'Bölümü kapat' : 'Bölümü aç'} className={cn(className, 'flex w-full cursor-pointer items-center gap-1 border-0 bg-transparent text-left hover:text-strong')} onClick={onToggle}>{label}<ChevronRight aria-hidden="true" className={cn('size-3 transition-transform', open && 'rotate-90')} /></button>
}

function Sidebar({ favorites, onShortcuts, loungeCount, asking, page, setPage, open, close, runtime, mode, pinned, onTogglePin, data, agentCount, workCount, workspaceID, onWorkspace, onNewWorkspace, onManageWorkspaces, marketRest, pendingInstalls, pendingApprovals, onMarketplace }: { favorites: Omit<Parameters<typeof FavoriteLinks>[0], 'labelClass'>; onShortcuts: () => void; marketRest: string; pendingInstalls: number; pendingApprovals: number; onMarketplace: (rest: string) => void; agentCount: number; workCount: number; loungeCount: number; asking: boolean; page: Page; setPage: (p: Page) => void; open: boolean; close: () => void; runtime?: RuntimeInfo; mode: AgentShellApi['mode']; pinned: boolean; onTogglePin: () => void; data: Snapshot; workspaceID: string | null; onWorkspace: (id: string | null) => void; onNewWorkspace: () => void; onManageWorkspaces: () => void }) {
  const [hovered, setHovered] = useState(false)
  const [holdCollapsed, setHoldCollapsed] = useState(false)
  const [closedGroups, setClosedGroups] = useState(readClosedGroups)
  // Kapalı bölüm kullanıcıyı bekleyen bir şeyi saklamaz.
  const waits = (id: string) => ({ lounge: loungeCount > 0 || asking, 'work-items': workCount > 0, discover: pendingInstalls > 0, installed: pendingApprovals > 0 } as Record<string, boolean>)[id] ?? false
  const toggleGroup = (label: string) => setClosedGroups(current => { const next = current.includes(label) ? current.filter(item => item !== label) : [...current, label]; try { localStorage.setItem(CLOSED_GROUPS_KEY, JSON.stringify(next)) } catch { /* özel kip */ } return next })
  const blinking = asking && page !== 'lounge'
  // Ray, imleç kısa bir süre üstünde kalınca açılır. Anında açılsaydı ikonlar basma ile bırakma arasında
  // yer değiştirir ve tıklama kaybolurdu. Fare tıklamasının verdiği odak da rayı açmaz, yalnız klavye odağı açar.
  const peekTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(peekTimer.current), [])
  const peek = !pinned && hovered && !holdCollapsed
  const togglePin = () => {
    setHoldCollapsed(pinned)
    if (pinned) setHovered(false)
    onTogglePin()
  }
  const collapsed = !pinned && !peek
  const navButton = 'relative flex min-h-10 w-full cursor-pointer items-center gap-2.5 rounded-lg border-0 bg-transparent px-2.5 text-left text-[14px] font-semibold text-secondary enabled:hover:bg-hover enabled:hover:text-strong [&_svg]:size-[18px] [&_svg]:shrink-0'
  const navLabel = cn('px-2.5 pb-2 text-[11px] leading-4 font-semibold tracking-[.04em] text-faint uppercase', railHidden)
  return <>
    {open && <button className="sidebar-scrim hidden border-0 max-[880px]:fixed max-[880px]:inset-0 max-[880px]:z-[19] max-[880px]:block max-[880px]:bg-[var(--shadow-color-strong)]" aria-label="Menüyü kapat" onClick={close} />}
    <aside
      className={cn(
        'sidebar group/side fixed top-0 bottom-0 left-0 z-20 flex w-60 max-w-full min-w-0 flex-col overflow-hidden border-r border-line bg-sidebar px-3 pt-5 pb-3.5',
        'max-[880px]:w-[min(280px,90vw)] max-[880px]:transition-transform max-[880px]:duration-200',
        open ? 'sidebar-open max-[880px]:translate-x-0' : 'max-[880px]:-translate-x-full',
        pinned ? 'sidebar-pinned' : 'sidebar-rail min-[881px]:transition-[width,box-shadow] min-[881px]:duration-[180ms] min-[881px]:ease-[ease]',
        peek && 'sidebar-peek min-[881px]:z-30 min-[881px]:shadow-[12px_0_32px_var(--shadow-color)]',
        'min-[881px]:data-[collapsed=true]:w-16 min-[881px]:data-[collapsed=true]:px-2 min-[881px]:data-[collapsed=true]:pt-[18px] min-[881px]:data-[collapsed=true]:pb-3',
      )}
      data-collapsed={collapsed ? 'true' : undefined}
      data-testid="main-sidebar"
      onMouseEnter={() => { if (holdCollapsed) return; window.clearTimeout(peekTimer.current); peekTimer.current = window.setTimeout(() => setHovered(true), 200) }}
      onMouseLeave={() => { window.clearTimeout(peekTimer.current); setHovered(false); setHoldCollapsed(false) }}
      onFocusCapture={event => { if (!holdCollapsed && (event.target as HTMLElement).matches(':focus-visible')) setHovered(true) }}
      onBlurCapture={event => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
          setHovered(false)
          setHoldCollapsed(false)
        }
      }}
    >
      <div className={cn('brand flex items-center gap-3 px-[7px] pb-4 text-[18px] font-bold', 'min-[881px]:group-data-[collapsed=true]/side:flex-col min-[881px]:group-data-[collapsed=true]/side:items-center min-[881px]:group-data-[collapsed=true]/side:gap-2 min-[881px]:group-data-[collapsed=true]/side:px-0 min-[881px]:group-data-[collapsed=true]/side:pb-3')}>
        <span className="brand-mark flex size-[34px] shrink-0 items-center justify-center rounded-lg border border-line text-strong [&_svg]:block [&_svg]:size-[22px]" aria-hidden="true"><BrandMark /></span>
        <strong className={cn('min-w-0 flex-1', railHidden)}>AgentShell</strong>
        <IconButton testId="sidebar-pin" className={cn('sidebar-pin ml-auto !size-8 !min-h-8 max-[880px]:!hidden', 'min-[881px]:group-data-[collapsed=true]/side:!ml-0')} label={pinned ? 'Kenar çubuğunu daralt' : 'Kenar çubuğunu sabitle'} pressed={pinned} onClick={togglePin}>{pinned ? <PanelLeftClose /> : <PanelLeftOpen />}</IconButton>
        <IconButton className="sidebar-close ml-auto !hidden max-[880px]:!inline-flex" label="Menüyü kapat" onClick={close}><X /></IconButton>
      </div>
      <WorkspacePicker data={data} selectedID={workspaceID} onSelect={id => { onWorkspace(id); close() }} onNew={onNewWorkspace} onManage={onManageWorkspaces} />
      <div className={cn('px-[7px] pb-4 text-[12px] text-secondary', 'min-[881px]:group-data-[collapsed=true]/side:flex min-[881px]:group-data-[collapsed=true]/side:flex-col min-[881px]:group-data-[collapsed=true]/side:items-center min-[881px]:group-data-[collapsed=true]/side:px-0')} aria-label="Sunucu ve MCP bağlantı durumu">
        <div className="flex min-h-[26px] items-center gap-[9px] min-[881px]:group-data-[collapsed=true]/side:min-h-[18px] min-[881px]:group-data-[collapsed=true]/side:justify-center"><i className={cn('inline-block size-[7px] rounded-full', connectionDot(runtime?.status ?? 'unknown'))} /><span className={railHidden}>{mode === 'demo' ? 'Tarayıcı demosu' : runtime ? `Sunucu ${stateText(runtime.status)}` : 'Sunucu durumu yükleniyor'}</span></div>
        <div className={cn('flex min-h-[26px] items-center gap-[9px] min-[881px]:group-data-[collapsed=true]/side:min-h-[18px] min-[881px]:group-data-[collapsed=true]/side:justify-center', !runtime?.mcp.count && 'text-muted')}><i className={cn('inline-block size-[7px] rounded-full', runtime?.mcp.count ? connectionDot('running') : 'bg-faint')} /><span className={railHidden}>{runtime ? runtime.mcp.count ? `${runtime.mcp.count} MCP istemcisi` : 'MCP istemcisi yok' : 'MCP durumu yükleniyor'}</span></div>
        {!!runtime?.mcp.clients.length && <div className={cn('flex flex-wrap gap-1 pt-[3px] pl-4', railHidden)}><ClientChips clients={runtime.mcp.clients} /></div>}
      </div>
      <nav className="min-h-0 flex-1 overflow-y-auto" aria-label="Ana menü">
        <div className={railHidden}><FavoriteLinks {...favorites} onOpen={item => { favorites.onOpen(item); close() }} labelClass={navLabel} /></div>
        {NAV_GROUPS.map(group => <div className={cn('nav-group mb-[22px] min-[881px]:group-data-[collapsed=true]/side:mb-2.5')} key={group.id}>
          <NavHeading label={group.label} className={navLabel} open={!closedGroups.includes(group.id)} onToggle={() => toggleGroup(group.id)} />
          {group.links.filter(([id]) => !closedGroups.includes(group.id) || navPage(page) === id || waits(id)).map(([id, label, icon]) => <button key={id} type="button" aria-label={label} aria-current={navPage(page) === id ? 'page' : undefined} className={cn(navButton, 'min-[881px]:group-data-[collapsed=true]/side:justify-center min-[881px]:group-data-[collapsed=true]/side:px-0', navPage(page) === id && 'bg-nav font-bold text-green-strong', id === 'lounge' && blinking && 'ask-blink')} title={id === 'lounge' && asking ? 'Meydan: izin bekleyen ajan var' : label} onClick={() => { setPage(id); close() }}>{icon}<span className={cn('min-w-0 truncate', railHidden)}>{label}</span>{id === 'lounge' && loungeCount > 0 && <em data-testid="lounge-count" className={cn('ml-auto rounded-full bg-blue-soft px-1.5 text-[11px] leading-[18px] font-semibold text-blue-text not-italic', blinking && 'bg-surface text-red-text', railHidden)}>{loungeCount > 99 ? '99+' : loungeCount}</em>}{id === 'work-items' && workCount > 0 && <em data-testid="work-items-count" className={cn('ml-auto rounded-full bg-amber px-1.5 text-[11px] leading-[18px] font-semibold text-on-accent not-italic', railHidden)}>{workCount}</em>}{id === 'agents' && agentCount > 0 && <em data-testid="agents-count" className={cn('ml-auto rounded-full border border-line px-1.5 text-[11px] leading-[18px] text-muted not-italic', railHidden)}>{agentCount}</em>}{page === id && <i className={cn('absolute top-[9px] -left-3 bottom-[9px] w-[3px] rounded-sm bg-green', railHidden)} />}</button>)}
        </div>)}
        <div className="nav-group mb-[22px] min-[881px]:group-data-[collapsed=true]/side:mb-2.5" data-testid="marketplace-nav">
          <NavHeading label="Pazar yeri" className={navLabel} open={!closedGroups.includes('Marketplace')} onToggle={() => toggleGroup('Marketplace')} />
          {([['', 'Keşfet', <Compass />, 'discover'], ['installed', 'Kurulu', <PackageCheck />, 'installed'], ['sources', 'Kaynaklar', <Library />, 'sources']] as [string, string, React.ReactNode, string][]).filter(([, , , section]) => !closedGroups.includes('Marketplace') || waits(section) || (page === 'marketplace' && sidebarSection(marketRest) === section)).map(([rest, label, icon, section]) => {
            const active = page === 'marketplace' && sidebarSection(marketRest) === section
            return <button key={section} type="button" aria-label={label} title={label} data-testid={`marketplace-nav-${section}`} aria-current={active ? 'page' : undefined} className={cn(navButton, 'min-[881px]:group-data-[collapsed=true]/side:justify-center min-[881px]:group-data-[collapsed=true]/side:px-0', active && 'bg-nav font-bold text-green-strong')} onClick={() => { onMarketplace(rest); close() }}>{icon}<span className={cn('min-w-0 truncate', railHidden)}>{label}</span>{section === 'discover' && pendingInstalls > 0 && <em data-testid="marketplace-pending-count" className={cn('ml-auto rounded-full bg-amber px-1.5 text-[11px] leading-[18px] font-semibold text-on-accent not-italic', railHidden)}>{pendingInstalls}</em>}{section === 'installed' && pendingApprovals > 0 && <em data-testid="marketplace-approval-count" className={cn('ml-auto rounded-full bg-amber px-1.5 text-[11px] leading-[18px] font-semibold text-on-accent not-italic', railHidden)}>{pendingApprovals}</em>}{active && <i className={cn('absolute top-[9px] -left-3 bottom-[9px] w-[3px] rounded-sm bg-green', railHidden)} />}</button>
          })}
        </div>
      </nav>
      <div className="mt-auto border-t border-line-soft pt-2.5"><button type="button" aria-label="Kısayollar" title="Kısayollar" className={cn(navButton, 'min-[881px]:group-data-[collapsed=true]/side:justify-center min-[881px]:group-data-[collapsed=true]/side:px-0')} onClick={() => { close(); onShortcuts() }}><Keyboard /><span className={cn('min-w-0 flex-1 truncate', railHidden)}>Kısayollar</span><span className={railHidden}><Keys>{`${modKey}K`}</Keys></span></button><button type="button" aria-label="Ayarlar" title="Ayarlar" className={cn(navButton, 'min-[881px]:group-data-[collapsed=true]/side:justify-center min-[881px]:group-data-[collapsed=true]/side:px-0', page === 'settings' && 'bg-nav font-bold text-green-strong')} onClick={() => { setPage('settings'); close() }}><Settings /><span className={cn('min-w-0 truncate', railHidden)}>Ayarlar</span></button><div className={cn('flex justify-between px-[9px] pt-[15px] text-[12px] text-faint', railHidden)}><span>v0.2.4</span><span>{mode === 'demo' ? 'Demo' : runtime ? `PID ${runtime.pid}` : 'PID —'}</span></div></div>
    </aside>
  </>
}

function PageLoading() {
  const block = 'animate-pulse rounded-[7px] border border-line bg-raised'
  return <div className="grid gap-3" role="status" aria-label="Yükleniyor" data-testid="page-loading">
    <div className="grid grid-cols-4 gap-3 max-[880px]:grid-cols-2">{[0, 1, 2, 3].map(item => <div key={item} className={cn(block, 'h-[104px]')} />)}</div>
    <div className={cn(block, 'h-56')} />
  </div>
}

// Başlıktaki arama kutusunun süzdüğü sayfalar.
// Mac uygulaması bildirimin adresini sayfayı yeniden yüklemeden bununla açar.
;(window as { agentshellOpen?: typeof openPlace }).agentshellOpen = openPlace

// loungeWaiting tahtada kullanıcıdan bir şey bekleyen ya da engelli açık maddelerdir. Onay bekleyen sohbet Meydan'da ajanın kendisiyle görünür.
const loungeWaiting = (board: WorkBoard | null): WaitingItem[] => (board?.groups ?? []).filter(group => group.id !== 'done').flatMap(group => group.items).filter(item => item.waiting_reason && item.waiting_reason !== 'Onay bekleyen chat').map(item => ({ key: item.key, title: item.title, reason: item.waiting_reason! }))

// Runs sayfasının üç sekmesi vardır; her sekmenin kendi adresi korunur (/runs, /history, /logs).
const runTabs: [Page, string][] = [['runs', 'Aktif'], ['history', 'Geçmiş'], ['logs', 'Günlükler']]
const isRunTab = (page: Page) => runTabs.some(([id]) => id === page)
// navPage sayfanın kenar çubuğundaki karşılığıdır.
const navPage = (page: Page): Page => isRunTab(page) ? 'runs' : page

const searchPages: Page[] = ['dashboard', 'runs', 'history', 'services', 'tasks', 'stacks']

function SummaryCards({ snapshot, navigate }: { snapshot: Snapshot; navigate: (page: Page) => void }) {
  // Kartlar ilgili sayfaya götürür. Hata varsa dördüncü kart kırmızıya döner ve "Review" çağrısı gösterir.
  const { running, ports, failed, commands } = snapshot.summary
  return <section aria-label="Özet" className="mb-6 flex flex-wrap gap-3 max-[620px]:gap-2">
    <StatCard tone="green" icon={<Play />} value={running} label="Çalışan · etkin süreç" onClick={() => navigate('runs')} />
    <StatCard tone="blue" icon={<Network />} value={ports} label="Dinlenen port · localhost" onClick={() => navigate('ports')} />
    <StatCard tone={failed ? 'red' : 'neutral'} icon={<CircleAlert />} value={failed} label="Hata · son 24 saat" trailing={failed ? 'İncele →' : undefined} onClick={() => navigate('history')} />
    <StatCard icon={<Terminal />} value={commands} label="Komut · bugün" onClick={() => navigate('history')} />
  </section>
}

function PortAction({ port, className }: { port: Listener; className?: string }) {
  const copy = () => navigator.clipboard?.writeText(address(port))
  const action = cn(button, buttonSmall, 'min-h-8 px-2.5 text-[12px] [&_svg]:size-3', className)
  return httpPort(port)
    ? <a className={action} href={`${port.protocol}://localhost:${port.port}`} target="_blank" rel="noreferrer" aria-label={`${port.port} portunu aç`}>Aç :{port.port}<ExternalLink /></a>
    : <button className={action} onClick={copy} aria-label={`${port.port} portunun adresini kopyala`}><Copy /> Adresi kopyala</button>
}

// Run satırlarının ortak ölçüsü: satır arası ince çizgi, solda halkalı durum noktası, sağda sabit genişlikte eylem sütunu.
const dashRow = 'flex min-h-[68px] items-stretch border-t border-line-soft hover:bg-hover max-[620px]:flex-col'
const dashRowMain = 'grid min-w-0 flex-1 cursor-pointer items-center gap-x-5 border-0 bg-transparent py-3 pr-2 pl-5 text-left text-inherit max-[620px]:px-4'
const dashRowActions = 'flex shrink-0 items-center justify-end gap-1 pr-4 pl-2 max-[620px]:w-full max-[620px]:justify-start max-[620px]:px-4 max-[620px]:pb-3'
const dashMetric = 'flex min-w-0 flex-col justify-center gap-0.5'
const dashValue = 'truncate text-[13px] leading-[18px] font-bold text-strong'
const dashCaption = 'truncate text-[11px] leading-4 text-faint'
const runPortChip = 'rounded-md bg-blue-soft px-2 font-mono text-[12px] leading-[22px] font-bold text-blue-text'
const runDotRing = (status?: string) => status === 'running' ? 'bg-accent shadow-[0_0_0_4px_var(--green-soft)]' : status === 'starting' || status === 'stopping' ? 'bg-amber shadow-[0_0_0_4px_var(--amber-soft)]' : status === 'failed' ? 'bg-red shadow-[0_0_0_4px_var(--red-soft)]' : 'bg-faint'
const rowIconButton = 'size-7 [&_svg]:size-3.5'

// Sol şerit canlı durumu gösterir: çalışıyor yeşil, bekleyen ya da bozuk sarı, hata kırmızı, kapalı boş.
const liveEdge = (state?: string) =>
  ['running', 'ready', 'listening'].includes(state ?? '') ? 'border-l-green'
  : ['starting', 'stopping', 'partial', 'degraded', 'restarting', 'checking', 'started_unverified'].includes(state ?? '') ? 'border-l-amber'
  : ['failed', 'unhealthy'].includes(state ?? '') ? 'border-l-red'
  : 'border-l-transparent'

export function RunCard({ run, select, act, busy, accepting = true }: { run: Run; select: (tab?: DetailTab) => void; act: (action: 'stop' | 'restart') => void; busy: boolean; accepting?: boolean }) {
	const actor = mcpSourceLabel(run.source)
  // Docker sürücüsünün Run'ında process yok; PID/CPU yerine container sayısı, sorunlu container ve sağlık gösterilir.
  const docker = run.shell === 'native/docker' || !!run.containers?.length
  const containers = run.containers ?? []
  const up = containers.filter(container => container.state === 'running').length
  const broken = containers.find(container => container.state !== 'running')
  const health = ['unhealthy', 'starting', 'healthy'].find(value => containers.some(container => container.health === value))
  const state = docker ? dockerDisplayState({ status: run.status, docker_note: run.docker_note, containers }) : run.status
  const ports = run.listeners ?? []
  return <article className={dashRow} data-testid={`run-card-${run.id}`}>
    <button className={cn(dashRowMain, 'grid-cols-[minmax(0,1fr)_88px_minmax(150px,210px)_minmax(150px,190px)] max-[1280px]:grid-cols-[minmax(0,1fr)_88px_minmax(140px,190px)] max-[880px]:grid-cols-[minmax(0,1fr)_88px] max-[620px]:grid-cols-[minmax(0,1fr)_auto]')} onClick={() => select()} aria-label={`${run.label} çalıştırmasını incele`}>
      <div className="flex min-w-0 items-center gap-3.5">
        <i className={cn('size-2.5 shrink-0 rounded-full', runDotRing(run.status))} />
        <div className="flex min-w-0 flex-col justify-center gap-0.5">
          <span className="flex min-w-0 items-center gap-2"><strong className="truncate text-[15px] leading-[22px] font-bold text-strong">{runTitle(run)}</strong><BranchBadge run={run} />{docker && <span className="shrink-0 rounded bg-blue-soft px-1.5 text-[11px] leading-5 font-semibold text-blue-text">docker</span>}{actor && <span className="shrink-0 rounded bg-green-soft px-1.5 text-[11px] leading-5 font-semibold whitespace-nowrap text-green-strong">{actor}</span>}</span>
          <span className="flex min-w-0 items-baseline gap-2 text-[12px] leading-[18px]" title={`${run.command}\n${run.cwd}`}><code className="min-w-0 truncate font-mono text-faint">{run.command}</code><span className="min-w-0 shrink-[3] truncate text-faint">{run.cwd}</span></span>
        </div>
      </div>
      <div className={dashMetric}><span className={dashValue}>{duration(run.started_at)}</span><span className={dashCaption}>Çalışma süresi</span></div>
      {docker
        ? <div className={cn(dashMetric, 'max-[880px]:hidden')} data-testid="run-card-containers"><span className={dashValue}>{containers.length ? `${up}/${containers.length} konteyner ayakta` : 'Henüz konteyner yok'}</span>{broken ? <span className="truncate text-[11px] leading-4 text-red-text" title={broken.name}>{broken.name} {stateText(broken.state)}{broken.exit_code ? ` (${broken.exit_code})` : ''}</span> : <span className={cn(dashCaption, 'font-mono')}>{containers.flatMap(container => container.ports ?? []).map(port => `:${port}`).join(' ') || 'Yayımlanan port yok'}</span>}</div>
        : <div className={cn(dashMetric, 'max-[880px]:hidden')}>{ports.length ? <span className="flex min-w-0 flex-wrap gap-1.5">{ports.slice(0, 3).map(port => <span key={`${port.port}-${port.address ?? ''}`} className={runPortChip}>:{port.port}</span>)}</span> : <span className={dashValue}>—</span>}<span className={dashCaption}>{ports.length ? ports.slice(0, 3).map(port => port.name ?? port.protocol ?? 'port').join(' · ') : 'Port yok'}</span></div>}
      {docker
        ? <div className={cn(dashMetric, 'items-start max-[1280px]:hidden')} title={run.docker_note}><Status value={state} className="font-semibold" /><DockerHealthBadge health={health} /></div>
        : <div className={cn(dashMetric, 'max-[1280px]:hidden')}><span className={dashValue}>{run.cpu_percent?.toFixed(1) ?? '—'}% CPU · {humanBytes(run.memory_bytes)}</span><span className={dashCaption}>PID {run.root_pid ?? '—'}</span></div>}
    </button>
    <div className={cn(dashRowActions, 'w-[248px]')}>
      {ports[0] && <PortAction port={ports[0]} />}
      <IconButton ghost label={`${run.label} günlüklerini aç`} onClick={() => select('Logs')}><ScrollText /></IconButton>
      {isConnectorRun(run) ? <ConnectorManaged testId={`run-connector-managed-${run.id}`} className="px-1" /> : <IconButton ghost testId={`restart-run-${run.id}`} label={`Yeniden başlat: ${run.label}`} onClick={() => act('restart')} disabled={busy || !accepting}><RotateCcw /></IconButton>}
      <IconButton ghost className={cn(iconButtonDangerSubtle, 'hover:text-red-text')} testId={`stop-run-${run.id}`} label={`Durdur: ${run.label}`} onClick={() => act('stop')} disabled={busy}><Square /></IconButton>
    </div>
  </article>
}

function RunStatusMark({ status }: { status?: string }) {
  const failed = status === 'failed' || status === 'killed'
  const tone = status === 'completed' || status === 'running' ? 'bg-green-soft text-green-strong' : failed ? 'bg-red-soft text-red-text' : running(status) ? 'bg-amber-soft text-amber-text' : 'bg-chip text-muted'
  return <span role="img" aria-label={stateLabel(status ?? 'unknown')} title={stateLabel(status ?? 'unknown')} className={cn('flex size-[18px] shrink-0 items-center justify-center rounded-full [&_svg]:size-[11px]', tone)}>{status === 'completed' ? <Check strokeWidth={3.2} /> : failed ? <X strokeWidth={3.2} /> : <i className="size-1.5 rounded-full bg-current" />}</span>
}

// Geçmiş, çalışma klasörüne göre gruplanmış kartlar: her grup bir klasör başlığı ve komut satırlarıdır.
export function HistoryTable({ runs, onSelect, onRunAgain, onPromote, full = false, accepting = true }: { runs: Run[]; onSelect: (r: Run, tab?: DetailTab) => void; onRunAgain?: (r: Run) => void; onPromote?: (r: Run) => void; full?: boolean; accepting?: boolean }) {
  const shown = full ? runs : runs.slice(0, 5)
  const showActions = full || !!onPromote
  if (!shown.length) return <div className={card}><Empty title="Henüz komut yok" detail="AgentShell üzerinden çalıştırılan komutlar burada görünür." /></div>
  const groups = new Map<string, Run[]>()
  for (const run of shown) groups.set(run.cwd, [...(groups.get(run.cwd) ?? []), run])
  const rowAction = cn(iconButtonGhost, 'size-[34px]')
  return <div className="flex flex-col gap-5">{[...groups].map(([cwd, items]) => <section className={cn(card, 'overflow-hidden')} key={cwd} data-testid="history-group">
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line-soft bg-table px-5 py-3">
      <FolderOpen className="size-4 shrink-0 text-faint" />
      <code className="font-mono text-[13px] font-bold text-strong" title={cwd}>{cwd.split('/').filter(Boolean).slice(-2).join('/') || cwd}</code>
      <span className="min-w-0 truncate text-[12px] text-faint">{cwd} · {items.length} komut</span>
    </div>
    {items.map(run => {
      const preview = outputTail(run.output_preview ?? '')
      return <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1 border-b border-line-soft px-5 py-2.5 last:border-b-0 hover:bg-hover max-[620px]:px-3.5" key={run.id}>
        <span className="w-[92px] shrink-0 text-[12px] leading-[18px] text-muted tabular-nums">{time(run.started_at)}</span>
        <RunStatusMark status={run.status} />
        <div className="flex min-w-0 flex-[1_1_240px] flex-col gap-0.5">
          <button type="button" className="command-link min-w-0 max-w-full cursor-pointer border-0 bg-transparent p-0 text-left text-inherit" data-testid={`history-command-${run.id}`} title={run.command} onClick={() => onSelect(run)}><strong className="block max-w-full truncate font-mono text-[13px] leading-5 font-normal text-strong">{run.command}</strong></button>
          {preview ? <button type="button" className="flex min-w-0 max-w-full cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-left font-mono text-[12px] leading-[18px] text-faint hover:text-secondary" data-testid={`history-output-${run.id}`} title="Tüm günlükleri aç" onClick={() => onSelect(run, 'Logs')}><span aria-hidden="true">→</span><span className="truncate">{preview}</span></button> : <span className="text-[12px] leading-[18px] text-faint">Çıktı yok</span>}
        </div>
        <KnownErrorChip title={run.known_error} />
        <BranchBadge run={run} />
        <span className={sourceBadge(run.source)}>{sourceName(run.source ?? 'User')}</span>
        <span className="min-w-10 shrink-0 text-right text-[12px] leading-[18px] font-semibold text-secondary tabular-nums">{duration(run.started_at, run.ended_at)}</span>
        {showActions && <div className="flex shrink-0 items-center gap-0.5">
          {full && <button type="button" className={rowAction} data-testid={`history-logs-${run.id}`} aria-label={`Tüm günlükleri aç: ${run.command}`} title="Tüm günlükleri aç" onClick={() => onSelect(run, 'Logs')}><ScrollText /></button>}
          {full && !isConnectorRun(run) && (running(run.status) ? <span className="size-[34px]" /> : <button type="button" className={cn(rowAction, 'text-green hover:text-green')} data-testid={`history-rerun-${run.id}`} aria-label={`Yeniden çalıştır: ${run.command}`} title="Yeniden çalıştır" onClick={() => onRunAgain?.(run)} disabled={!accepting}><Play /></button>)}
          {isConnectorRun(run) ? <ConnectorManaged testId={`history-connector-managed-${run.id}`} /> : run.command_definition_id ? <span className="flex size-[34px] items-center justify-center text-green [&_svg]:size-4" role="img" aria-label="Kayıtlı komutlara eklendi" title="Kayıtlı komutlara eklendi"><Check /></span> : <button type="button" className={rowAction} data-testid={`history-promote-${run.id}`} aria-label={`Kayıtlı komut olarak kaydet: ${run.command}`} title="Komutu kaydet" onClick={() => onPromote?.(run)}><BookmarkPlus /></button>}
        </div>}
      </div>
    })}
  </section>)}</div>
}

// Kaynak rozeti: AI istemcileri mavi, diğerleri nötr. Pano ve geçmiş aynı rozeti kullanır.
const sourceBadge = (source?: string, extra = '') => cn('max-w-28 shrink-0 truncate rounded bg-chip px-1.5 text-[11px] leading-[18px] font-bold whitespace-nowrap text-secondary', sourceTone(source), extra)

// Pano için tek satırlık komut listesi; çıktı ve ayrıntı satıra tıklayınca açılan run panelinde.
// Tam liste History sayfasında kalır.
export function RecentRunsList({ runs, onSelect, onPromote, onRunAgain, accepting = true, limit = 6 }: { runs: Run[]; onSelect: (r: Run, tab?: DetailTab) => void; onPromote?: (r: Run) => void; onRunAgain?: (r: Run) => void; accepting?: boolean; limit?: number }) {
  const shown = runs.slice(0, limit)
  if (!shown.length) return <p className="m-0 border-t border-line-soft px-5 py-4 text-[13px] text-muted">Henüz komut yok.</p>
  return <ul className="m-0 list-none border-t border-line-soft p-0">{shown.map(run => <li key={run.id} className="flex min-h-12 items-center gap-3.5 border-b border-line-soft py-1.5 pr-3 pl-5 last:border-b-0 hover:bg-hover max-[620px]:gap-2.5 max-[620px]:pl-3.5" data-testid={`recent-run-${run.id}`}>
    <span className="w-[84px] shrink-0 text-[12px] text-faint tabular-nums max-[620px]:hidden">{time(run.started_at)}</span>
    <i className={cn('block size-2 shrink-0 rounded-full', runDot(run.status))} title={run.status && stateLabel(run.status)} />
    <button type="button" className="command-link min-w-0 flex-1 cursor-pointer border-0 bg-transparent p-0 text-left text-inherit" data-testid={`history-command-${run.id}`} title={run.command} onClick={() => onSelect(run, 'Logs')}><strong className="block truncate font-mono text-[13px] leading-5 font-normal text-strong">{run.command}</strong></button>
    <span className="min-w-9 shrink-0 text-right text-[12px] text-faint tabular-nums max-[620px]:hidden">{duration(run.started_at, run.ended_at)}</span>
    <KnownErrorChip title={run.known_error} />
    <BranchBadge run={run} />
    <span className={sourceBadge(run.source, 'max-[620px]:hidden')}>{sourceName(run.source ?? 'User')}</span>
    <div className="flex shrink-0 items-center">
      {isConnectorRun(run) ? <ConnectorManaged testId={`recent-connector-managed-${run.id}`} className="px-1" /> : onRunAgain && !running(run.status) ? <button type="button" className={iconButtonGhost} data-testid={`recent-rerun-${run.id}`} aria-label={`Yeniden çalıştır: ${run.command}`} title="Yeniden çalıştır" onClick={() => onRunAgain(run)} disabled={!accepting}><Play /></button> : <span className="size-8" />}
      {isConnectorRun(run) ? null : run.command_definition_id ? <span className="flex size-8 items-center justify-center text-green [&_svg]:size-4" role="img" aria-label="Kayıtlı komutlara eklendi" title="Kayıtlı komutlara eklendi"><Check /></span> : <button type="button" className={iconButtonGhost} data-testid={`history-promote-${run.id}`} aria-label={`Kayıtlı komut olarak kaydet: ${run.command}`} title="Komutu kaydet" onClick={() => onPromote?.(run)}><BookmarkPlus /></button>}
    </div>
  </li>)}</ul>
}

function PortsTable({ ports, full = false }: { ports: Listener[]; full?: boolean }) {
  const shown = full ? ports : ports.slice(0, 5)
  return <div className={cn(tableWrap, '[&_table]:min-w-[560px] [&_th:first-child]:pl-5 [&_td:first-child]:pl-5 [&_th:last-child]:pr-5 [&_td:last-child]:pr-5 [&_td:last-child]:text-right [&_td]:h-12')}><table><thead><tr><th>Port</th><th>Servis</th><th>Çalıştırma</th><th>PID</th><th>Durum</th><th><span className="sr-only">Eylem</span></th></tr></thead><tbody>{shown.map((port, index) => <tr key={`${port.port}-${index}`}><td><strong className="font-mono text-[14px]">{port.port}</strong></td><td>{port.name ?? port.protocol ?? 'Bilinmiyor'}</td><td className="font-semibold text-strong">{port.run_label ?? '—'}</td><td className="tabular-nums">{port.pid || '—'}</td><td className="!py-2"><Status value={port.status ?? 'listening'} className="font-semibold [&_i]:size-[7px]" />{port.attribution === 'external' && <small className="mt-0.5 block text-[11px] leading-4 text-faint">Dış geçiş · güven: {confidenceName(port.confidence ?? 'inferred')}</small>}</td><td><PortAction port={port} /></td></tr>)}</tbody></table></div>
}

const QUICK_LAUNCH_PREVIEW = 8
const STACK_CARD_MEMBERS = 6

function QuickLaunchPanel({ data, busy, accepting, commandAction, recreateCommand, stackAction, openCommand, openStack, manage }: { data: Snapshot; busy: string; accepting: boolean; commandAction: (command: SavedCommand, action: 'start' | 'stop' | 'restart') => void; recreateCommand: (command: SavedCommand) => void; stackAction: (stack: Stack, action: 'start' | 'stop' | 'restart') => void; openCommand: (command: SavedCommand) => void; openStack: (stack: Stack) => void; manage: () => void }) {
  const commands = data.commands.filter(command => command.favorite)
  const stacks = data.stacks.filter(stack => stack.favorite)
  const scope = (projectID?: string, collectionID?: string) => {
    const project = data.projects.find(item => item.id === projectID)?.name ?? (projectID ? 'Bilinmeyen proje' : 'Atanmamış')
    const collection = data.collections.find(item => item.id === collectionID)?.name
    return collection ? `${project} · ${collection}` : project
  }
  const isCommandActive = (command: SavedCommand) => command.can_stop ?? running(command.status)
  const isStackActive = (stack: Stack) => {
    const members = stack.members ?? stack.commands ?? []
    const active = stack.running_count ?? members.filter(member => running(member.status)).length
    return running(stack.status) || stack.status === 'partial' || active > 0
  }
  type FavoriteEntry = { type: 'command'; item: SavedCommand } | { type: 'stack'; item: Stack }
  const favorites: FavoriteEntry[] = [
    ...commands.map(item => ({ type: 'command' as const, item })),
    ...stacks.map(item => ({ type: 'stack' as const, item })),
  ].sort((left, right) => {
    const leftActive = left.type === 'command' ? isCommandActive(left.item) : isStackActive(left.item)
    const rightActive = right.type === 'command' ? isCommandActive(right.item) : isStackActive(right.item)
    return Number(rightActive) - Number(leftActive)
  })
  const preview = favorites.slice(0, QUICK_LAUNCH_PREVIEW)
  const previewStacks = preview.flatMap(entry => entry.type === 'stack' ? [entry.item] : [])
  const previewCommands = preview.flatMap(entry => entry.type === 'command' ? [entry.item] : [])
  const track = useRef<HTMLDivElement>(null)
  const scrollTrack = (direction: -1 | 1) => track.current?.scrollBy({ left: direction * 624, behavior: 'smooth' })
  const allFavoritesButton = <button type="button" className={textButton} data-testid="all-favorites" onClick={manage}>Tüm favoriler{favorites.length ? ` (${favorites.length})` : ''} <ChevronRight /></button>
  const scrollButton = 'rounded-full text-secondary'
  // Yığınlar tam genişlikte satır, komutlar yatay kayan kartlar: tasarımın "Quick launch" düzeni.
  const stackIconTone = (status?: string) => status === 'running' ? 'bg-green-soft text-green-strong' : status === 'partial' ? 'bg-amber-soft text-amber-text' : 'bg-chip text-secondary'
  const launchAction = cn(button, buttonSmall, 'whitespace-nowrap')

  return <section className="mb-6 flex flex-col gap-3" aria-labelledby="quick-launch-title">
    <div className="flex items-center justify-between gap-3">
      <h2 id="quick-launch-title" className="m-0 text-[18px] leading-[26px] font-bold">Favoriler ve hızlı başlatma</h2>
      <div className="flex items-center gap-3">
        {allFavoritesButton}
        {previewCommands.length > 1 && <div className="flex gap-1.5 max-[620px]:hidden">
          <button type="button" className={cn(iconButton, scrollButton)} aria-label="Favorileri sola kaydır" onClick={() => scrollTrack(-1)}><ChevronRight className="rotate-180" /></button>
          <button type="button" className={cn(iconButton, scrollButton)} aria-label="Favorileri sağa kaydır" onClick={() => scrollTrack(1)}><ChevronRight /></button>
        </div>}
      </div>
    </div>
    {!favorites.length && <div className={card}><Empty title="Henüz favori yok" detail="Bir kayıtlı komutu ya da yığını yıldızla, burada hazır dursun." /></div>}
    {previewStacks.map(stack => {
      const members = stack.members ?? stack.commands ?? []
      const total = stack.total_count ?? members.length
      const active = stack.running_count ?? members.filter(member => running(member.status)).length
      const missing = Math.max(total - active, 0)
      const isActive = isStackActive(stack)
      return <article className={cn(card, 'flex flex-wrap items-center gap-x-6 gap-y-4 px-5 py-4')} key={stack.id} data-testid={`quick-stack-${stack.id}`}>
        <button type="button" className="flex min-w-0 flex-[1_1_240px] cursor-pointer items-center gap-4 border-0 bg-transparent p-0 text-left text-inherit" onClick={() => openStack(stack)} aria-label={`Ayrıntılar: ${stack.name}`}>
          <span className={cn('flex size-11 shrink-0 items-center justify-center rounded-[10px] [&_svg]:size-[22px]', stackIconTone(stack.status))}><Boxes /></span>
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="flex flex-wrap items-center gap-2.5"><strong className="text-[16px] leading-6 font-bold" title={stack.name}>{stack.name}</strong><span className="inline-flex items-center rounded bg-chip px-1.5 text-[11px] leading-[18px] font-bold tracking-[.04em] text-secondary">YIĞIN</span><Status value={stack.status} className="font-bold" /></span>
            <span className="truncate text-[13px] leading-[18px] text-muted">{scope(stack.project_id, stack.collection_id)} · {stack.resolved_environment || stack.environment || 'local'}</span>
          </span>
        </button>
        <div className="flex flex-[1_1_260px] flex-col gap-1.5" aria-label={`${active}/${total} çalışıyor`}>
          <div className="flex justify-between text-[13px] leading-[18px]"><span className="font-bold">{active}/{total} çalışıyor</span>{missing > 0 && active > 0 && <span className="font-semibold text-amber-text">{missing} eksik</span>}</div>
          <div className="flex gap-[3px]" aria-hidden="true">
            {active > 0 && <span className="h-2 rounded bg-accent" style={{ flex: active }} />}
            {missing > 0 && <span className={cn('h-2 rounded', active > 0 ? 'bg-amber-border' : 'bg-inset')} style={{ flex: missing }} />}
          </div>
        </div>
        <div className="flex gap-2">
          {isActive && <button data-testid={`quick-stop-stack-${stack.id}`} className={cn(launchAction, buttonDanger)} onClick={() => stackAction(stack, 'stop')} disabled={busy === stack.id}><Square /> Tümünü durdur</button>}
          {(!isActive || active < total) && <button data-testid={`quick-start-stack-${stack.id}`} className={cn(launchAction, buttonPrimary)} onClick={() => stackAction(stack, 'start')} disabled={busy === stack.id || !accepting}><Play /> {isActive ? `Eksikleri başlat${missing ? ` (${missing})` : ''}` : 'Tümünü başlat'}</button>}
        </div>
      </article>
    })}
    {previewCommands.length > 0 && <div className="relative">
      <div ref={track} className="flex snap-x snap-mandatory gap-3 overflow-x-auto scroll-smooth px-0.5 pt-0.5 pb-2.5 [scrollbar-width:thin]">
        {previewCommands.map(command => {
          const canStop = isCommandActive(command)
          const state = commandDisplayState(command)
          const kindLabel = command.driver === 'docker' ? `${kindName(command.kind)} · docker` : command.lifecycle_mode === 'external' ? `${kindName(command.kind)} · harici` : kindName(command.kind)
          const busyNow = busy === command.id
          return <article className={cn(card, 'flex w-[300px] flex-none snap-start flex-col gap-2.5 px-4 py-3.5 max-[620px]:w-[262px]')} key={command.id} data-testid={`quick-command-${command.id}`}>
            <div className="flex items-start gap-3">
              <button type="button" className="flex min-w-0 flex-1 cursor-pointer items-start gap-3 border-0 bg-transparent p-0 text-left text-inherit" onClick={() => openCommand(command)} aria-label={`Ayrıntılar: ${command.name}`}>
                <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-chip text-secondary [&_svg]:size-[18px]">{command.kind === 'service' ? <Server /> : <Zap />}</span>
                <span className="flex min-w-0 flex-1 flex-col"><strong className="truncate text-[14px] leading-5 font-bold" title={command.name}>{command.name}</strong><span className="truncate text-[12px] leading-[18px] text-muted" title={scope(command.project_id, command.collection_id)}><span>{kindLabel}</span> · {scope(command.project_id, command.collection_id)}</span></span>
              </button>
              {command.status === 'stopping' ? <button className={cn(iconButton, buttonDanger, 'shrink-0')} aria-label={`Durduruluyor: ${command.name}`} disabled><RefreshCw /></button>
                : canStop ? <button data-testid={`quick-stop-command-${command.id}`} className={cn(iconButton, buttonDanger, 'shrink-0')} aria-label={`Durdur: ${command.name}`} title="Durdur" onClick={() => commandAction(command, 'stop')} disabled={busyNow}><Square /></button>
                : <button data-testid={`quick-start-command-${command.id}`} className={cn(iconButton, 'shrink-0 border-green-border bg-green-soft text-green-strong hover:border-accent hover:bg-green-soft')} aria-label={`${command.kind === 'task' ? 'Çalıştır' : 'Başlat'}: ${command.name}`} title={command.kind === 'task' ? 'Çalıştır' : 'Başlat'} onClick={() => commandAction(command, 'start')} disabled={busyNow || !accepting}><Play /></button>}
            </div>
            <code className="block truncate rounded-md border border-line-soft bg-table px-2.5 py-1.5 font-mono text-[12px] leading-[18px] text-secondary" title={command.command}>{command.command}</code>
            <div className="flex min-h-8 items-center justify-between gap-2">
              <Status value={state} />
              {canStop && command.status !== 'stopping' && <div className="flex items-center">
                <IconButton ghost testId={`quick-restart-command-${command.id}`} label={`Yeniden başlat: ${command.name}`} onClick={() => commandAction(command, 'restart')} disabled={busyNow || !accepting}><RotateCcw /></IconButton>
                {!!command.docker?.compose_services?.length && <IconButton ghost testId={`quick-recreate-command-${command.id}`} label={`Yeniden oluştur: ${command.name} (compose değişikliklerini uygula)`} onClick={() => recreateCommand(command)} disabled={busyNow || !accepting}><RefreshCcwDot /></IconButton>}
              </div>}
            </div>
          </article>
        })}
      </div>
      <div aria-hidden="true" className="pointer-events-none absolute top-0 right-0 bottom-2.5 w-12 bg-gradient-to-r from-transparent to-bg max-[620px]:hidden" />
    </div>}
  </section>
}

function Dashboard({ data, select, runAction, runAgain, busy, navigate, promote, accepting, commandAction, recreateCommand, stackAction, openCommand, openStack, workspaceName }: { data: Snapshot; select: (r: Run, tab?: DetailTab) => void; runAction: (r: Run, a: 'stop' | 'restart') => void; runAgain: (r: Run) => void; busy: string; navigate: (p: Page) => void; promote: (r: Run) => void; accepting: boolean; commandAction: (command: SavedCommand, action: 'start' | 'stop' | 'restart') => void; recreateCommand: (command: SavedCommand) => void; stackAction: (stack: Stack, action: 'start' | 'stop' | 'restart') => void; openCommand: (command: SavedCommand) => void; openStack: (stack: Stack) => void; workspaceName?: string }) {
  const activeRuns = data.runs.filter(r => running(r.status))
  const failures = data.history.filter(run => run.status === 'failed')
  if (workspaceName) {
    return <>
      {!!data.stacks.length && <Panel title="Ortamlar / Yığınlar" action={<button className={textButton} onClick={() => navigate('stacks')}>Tümünü gör <ChevronRight /></button>}>
        <div className="grid max-h-[min(48vh,380px)] grid-cols-[repeat(auto-fill,minmax(260px,1fr))] gap-2.5 overflow-auto px-3 pb-3">{data.stacks.slice().sort((left, right) => {
          const rank = (status?: string) => status === 'running' ? 0 : status === 'partial' ? 1 : status === 'stopped' ? 2 : 3
          const byStatus = rank(left.status) - rank(right.status)
          return byStatus || left.name.localeCompare(right.name)
        }).map(stack => {
          const total = stack.total_count ?? (stack.members ?? stack.commands ?? []).length
          const active = stack.running_count ?? 0
          return <button type="button" className={cn('grid min-h-16 w-full cursor-pointer grid-cols-[minmax(0,1fr)_auto] items-center gap-3 rounded-lg border border-line border-l-[3px] bg-surface py-[11px] pr-3 pl-[11px] text-left text-inherit hover:bg-hover', stackEdge(stack.status))} data-testid={`workspace-stack-${stack.id}`} key={stack.id} onClick={() => openStack(stack)}>
            <span className="grid min-w-0 gap-1"><strong className="truncate text-[13px]">{stack.name}</strong><small className="font-mono text-[11px] leading-[1.3] text-muted">{active}/{total} çalışıyor</small></span>
            <span className="flex shrink-0 flex-nowrap items-center gap-2"><EnvBadge stack={stack} /><Status value={stack.status} /></span>
          </button>
        })}</div>
      </Panel>}
      {!!activeRuns.length && <Panel title="Şu an çalışanlar" action={<button className={textButton} onClick={() => navigate('runs')}>Tümünü gör <ChevronRight /></button>}>
        <div>{activeRuns.slice(0, 5).map(run => <RunCard key={run.id} run={run} select={tab => select(run, tab)} act={a => runAction(run, a)} busy={busy === run.id} accepting={accepting} />)}</div>
      </Panel>}
      <QuickLaunchPanel data={data} busy={busy} accepting={accepting} commandAction={commandAction} recreateCommand={recreateCommand} stackAction={stackAction} openCommand={openCommand} openStack={openStack} manage={() => navigate('services')} />
      {!!failures.length && <Panel title="Son hatalar" action={<button className={textButton} onClick={() => navigate('history')}>Tümünü gör <ChevronRight /></button>}>
        <RecentRunsList runs={failures} onSelect={select} onPromote={promote} onRunAgain={runAgain} accepting={accepting} limit={5} />
      </Panel>}
      <Panel title="Son çalıştırmalar" action={<button className={textButton} onClick={() => navigate('history')}>Tümünü gör <ChevronRight /></button>}>
        <RecentRunsList runs={data.history} onSelect={select} onPromote={promote} onRunAgain={runAgain} accepting={accepting} />
      </Panel>
    </>
  }
  return <><SummaryCards snapshot={data} navigate={navigate} />
    <QuickLaunchPanel data={data} busy={busy} accepting={accepting} commandAction={commandAction} recreateCommand={recreateCommand} stackAction={stackAction} openCommand={openCommand} openStack={openStack} manage={() => navigate('services')} />
    {!!activeRuns.length && <Panel title="Aktif çalıştırmalar" action={<button className={textButton} onClick={() => navigate('runs')}>Tümünü gör <ChevronRight /></button>}>
      <div>{activeRuns.slice(0, 3).map(run => <RunCard key={run.id} run={run} select={tab => select(run, tab)} act={a => runAction(run, a)} busy={busy === run.id} accepting={accepting} />)}</div>
    </Panel>}
    <div className="block">
      <Panel title="Komut geçmişi" action={<button className={textButton} onClick={() => navigate('history')}>Tümünü gör <ChevronRight /></button>}><RecentRunsList runs={data.history} onSelect={select} onPromote={promote} onRunAgain={runAgain} accepting={accepting} /></Panel>
      {!!data.ports.length && <Panel title="Port özeti" action={<button className={textButton} onClick={() => navigate('ports')}>Tümünü gör <ChevronRight /></button>}><PortsTable ports={data.ports} /></Panel>}
    </div>
  </>
}

function LogsPage({ data, api, workspaceLocked }: { data: Snapshot; api: AgentShellApi; workspaceLocked?: boolean }) {
  const [projectScope, setProjectScope] = useState('all')
  const [collectionScope, setCollectionScope] = useState('all')
  const [selectedKey, setSelectedKey] = useState('')
  const [content, setContent] = useState('')
  const [stderr, setStderr] = useState('')
  const [logFilter, setLogFilter] = useState<LogFilter>('all')
  const [logError, setLogError] = useState('')
  const [loading, setLoading] = useState(false)
  const [live, setLive] = useState(true)
  const [follow, setFollow] = useState(true)
  const [refreshToken, setRefreshToken] = useState(0)
  const [updatedAt, setUpdatedAt] = useState<Date>()
  const terminal = useRef<HTMLPreElement>(null)

  const entries = data.ports.flatMap((port, index) => {
    const run = data.runs.find(item => item.id === port.run_id)
      ?? data.runs.find(item => item.listeners?.some(listener => listener.port === port.port && (!port.pid || listener.pid === port.pid)))
    if (!run || !running(run.status)) return []
    const command = data.commands.find(item => item.id === run.command_definition_id)
      ?? data.commands.find(item => item.active_run_id === run.id)
    const projectID = run.project_id || command?.project_id || ''
    const project = data.projects.find(item => item.id === projectID)
    const collectionID = command?.collection_id || ''
    const collection = data.collections.find(item => item.id === collectionID)
    const scopeID = projectID || (command ? 'global' : 'unassigned')
    return [{
      key: `${run.id}:${port.port}:${port.address ?? index}`,
      port, run, scopeID, collectionID: collectionID || 'unfiled',
      projectName: project?.name || (projectID ? `Proje ${projectID}` : 'Atanmamış'),
      collectionName: collection?.name || (collectionID ? `Koleksiyon ${collectionID}` : 'Proje kökü'),
    }]
  })

  const projectTabs = [{ id: 'all', name: 'Tüm projeler' }]
  for (const entry of entries) if (!projectTabs.some(tab => tab.id === entry.scopeID)) projectTabs.push({ id: entry.scopeID, name: entry.projectName })
  const projectEntries = projectScope === 'all' ? entries : entries.filter(entry => entry.scopeID === projectScope)
  const collectionTabs = [{ id: 'all', name: 'Tüm koleksiyonlar' }]
  for (const entry of projectEntries) if (!collectionTabs.some(tab => tab.id === entry.collectionID)) collectionTabs.push({ id: entry.collectionID, name: entry.collectionName })
  const visibleEntries = collectionScope === 'all' ? projectEntries : projectEntries.filter(entry => entry.collectionID === collectionScope)
  const visibleKey = visibleEntries.map(entry => entry.key).join('|')
  const selected = visibleEntries.find(entry => entry.key === selectedKey) ?? visibleEntries[0]
  const selectedRunID = selected?.run.id

  useEffect(() => {
    if (!visibleEntries.some(entry => entry.key === selectedKey)) setSelectedKey(visibleEntries[0]?.key ?? '')
  }, [selectedKey, visibleKey])
  useEffect(() => {
    if (!collectionTabs.some(tab => tab.id === collectionScope)) setCollectionScope('all')
  }, [collectionScope, projectScope, collectionTabs.map(tab => tab.id).join('|')])
  useEffect(() => {
    if (!selectedRunID) { setContent(''); setStderr(''); setLogError(''); setLoading(false); return }
    let cancelled = false
    const load = async (initial = false) => {
      if (initial) setLoading(true)
      try {
        const [response, errorResponse] = await Promise.all([api.getLogs(selectedRunID), api.getLogs(selectedRunID, 'stderr').catch(() => ({ content: '' }))])
        if (!cancelled) { setContent(response.content); setStderr(errorResponse.content); setLogError(''); setUpdatedAt(new Date()) }
      } catch (error) {
        if (!cancelled) setLogError(error instanceof Error ? error.message : 'Günlükler okunamadı')
      } finally { if (!cancelled && initial) setLoading(false) }
    }
    setContent(''); setStderr(''); setLogError(''); load(true)
    const timer = live ? window.setInterval(() => load(), 1000) : undefined
    return () => { cancelled = true; if (timer) window.clearInterval(timer) }
  }, [api, selectedRunID, live, refreshToken])
  useEffect(() => {
    if (follow && terminal.current) terminal.current.scrollTop = terminal.current.scrollHeight
  }, [content, follow])

  const chooseProject = (id: string) => { setProjectScope(id); setCollectionScope('all'); setSelectedKey('') }
  const scopeRow = 'grid min-h-12 grid-cols-[80px_minmax(0,1fr)] items-center gap-3 border-b border-line-soft px-4 py-1.5 max-[620px]:grid-cols-1 max-[620px]:items-start max-[620px]:gap-[5px]'
  const scopeLabel = 'text-[11px] font-bold tracking-[.07em] text-faint uppercase'
  const scopeTabs = 'flex gap-1.5 overflow-x-auto p-0.5'
  const scopeTab = 'h-[30px] shrink-0 cursor-pointer rounded-full border border-line bg-table px-3 text-[12px] font-semibold text-muted hover:border-line-strong hover:text-strong'
  const scopeTabOn = 'border-green-border bg-green-soft font-bold text-green-strong hover:border-green-border hover:text-green-strong'
  const portTab = 'grid min-w-[190px] shrink-0 cursor-pointer grid-cols-[auto_auto_1fr] items-center gap-x-[7px] gap-y-[3px] rounded-t-lg border border-b-0 border-transparent bg-transparent px-[11px] pt-[9px] pb-2 text-left text-muted hover:bg-hover'
  return <section className={cn(card, 'min-h-[calc(100vh-112px)] overflow-hidden')} data-testid="logs-page">
    {!workspaceLocked && <div className={scopeRow}><span className={scopeLabel}>Proje</span><div className={scopeTabs} role="tablist" aria-label="Günlük projeleri">{projectTabs.map(tab => <button key={tab.id} role="tab" aria-selected={projectScope === tab.id} className={cn(scopeTab, projectScope === tab.id && scopeTabOn)} onClick={() => chooseProject(tab.id)}>{tab.name}</button>)}</div></div>}
    <div className={scopeRow}><span className={scopeLabel}>Koleksiyon</span><div className={scopeTabs} role="tablist" aria-label="Günlük koleksiyonları">{collectionTabs.map(tab => <button key={tab.id} role="tab" aria-selected={collectionScope === tab.id} className={cn(scopeTab, collectionScope === tab.id && scopeTabOn)} onClick={() => { setCollectionScope(tab.id); setSelectedKey('') }}>{tab.name}</button>)}</div></div>
    {!entries.length ? <div className="min-h-[430px]"><Empty title="Açık portlu günlük yok" detail="Kabuk çıktısını burada izlemek için port dinleyen bir servis başlat." /></div> : !visibleEntries.length ? <div className="min-h-[430px]"><Empty title="Bu kapsamda port yok" detail="Başka bir proje ya da koleksiyon seç." /></div> : <>
      <div className="flex gap-0.5 overflow-x-auto border-b border-line bg-table px-3 pt-2.5" role="tablist" aria-label="Açık port günlükleri">{visibleEntries.map(entry => <button key={entry.key} role="tab" aria-selected={selected?.key === entry.key} className={cn(portTab, selected?.key === entry.key && '-mb-px border-line bg-surface text-strong hover:bg-surface')} onClick={() => setSelectedKey(entry.key)}><span className="size-[7px] rounded-full bg-accent shadow-[0_0_0_3px_var(--green-soft)]" /><strong className="font-mono text-[12px] font-bold">:{entry.port.port}</strong><span className="truncate text-[13px]">{entry.port.name ?? entry.run.label}</span><small className="col-start-2 col-end-[-1] truncate text-[11px] text-faint">{entry.projectName} · {entry.collectionName}</small></button>)}</div>
      {selected && <div className="flex min-h-[calc(100vh-262px)] flex-col bg-terminal">
        <header className="flex min-h-[57px] flex-wrap items-center justify-between gap-x-4 gap-y-2.5 border-b border-line-soft bg-surface px-4 py-2 max-[620px]:flex-col max-[620px]:items-start"><div className="flex min-w-0 items-center gap-[13px]"><div className="flex min-w-0 flex-col gap-0.5"><strong className="text-[14px] leading-5">{selected.run.label}</strong><small className="truncate text-[12px] text-faint">{selected.projectName} / {selected.collectionName} / :{selected.port.port}</small></div></div><div className="flex flex-wrap items-center gap-2 max-[620px]:w-full"><LogFilterControls className="mr-1" value={logFilter} setValue={setLogFilter} errors={classifiedLogLines(content, stderr).filter(line => line.error).length} /><label className="flex cursor-pointer items-center gap-1.5 text-[12px] whitespace-nowrap text-secondary"><input type="checkbox" checked={follow} onChange={event => setFollow(event.target.checked)} /> Çıktıyı izle</label><button className={cn(button, buttonSmall, 'min-h-8 px-2.5 text-[12px] [&_svg]:size-[13px]', live && 'border-green-border text-green-strong font-bold')} onClick={() => setLive(value => !value)}><Activity /> {live ? 'Canlı' : 'Duraklatıldı'}</button><IconButton ghost label="Günlükleri yenile" onClick={() => setRefreshToken(value => value + 1)}><RefreshCw /></IconButton><CopyButton named small text={!loading && !logError && content ? displayedLogText(content, stderr, logFilter) : ''} label="Günlükleri kopyala" testId="copy-logs-live-log-terminal" /></div></header>
        {loading ? <pre ref={terminal} className={liveTerminal} data-testid="live-log-terminal">$ birleşik stdout/stderr akışına bağlanılıyor…</pre> : logError ? <pre ref={terminal} className={liveTerminal} data-testid="live-log-terminal">$ günlük akışı hatası: {logError}</pre> : content ? <LogOutput content={content} stderr={stderr} filter={logFilter} elementRef={terminal} className={liveTerminal} testId="live-log-terminal" /> : <pre ref={terminal} className={liveTerminal} data-testid="live-log-terminal">$ bağlandı, süreç çıktısı bekleniyor…</pre>}
        <footer className="flex min-h-[37px] flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-t border-line bg-table px-4 py-1.5 text-[11px] text-faint max-[620px]:flex-col max-[620px]:items-start"><span className="flex max-w-[60%] items-center max-[620px]:w-full max-[620px]:max-w-full"><code className="max-w-full truncate font-mono text-[12px] text-muted max-[620px]:w-full">$ {selected.run.command}</code><CopyButton text={selected.run.command} label="Komutu kopyala" testId="copy-live-command" compact /></span><span>{updatedAt ? `Güncellendi: ${updatedAt.toLocaleTimeString('tr-TR')}` : 'Bağlanıyor…'} · Hatalar: eşleşmeyen stderr ve açıkça hata düzeyindeki satırlar · son 300 satır</span></footer>
      </div>}
    </>}
  </section>
}

function Empty({ title, detail }: { title: string; detail: string }) { return <div className="flex min-h-40 flex-col items-center justify-center gap-1.5 text-faint [&_svg]:size-5"><FileTerminal /><strong className="text-[12px] text-ink">{title}</strong><span className="text-[12px]">{detail}</span></div> }

function provenance(command: SavedCommand) {
  const parts = []
  if (command.created_by) parts.push(`Ekleyen: ${sourceName(command.created_by)}`)
  if (command.created_from_run_id) parts.push('Geçmişten kaydedildi')
  if (command.discovery_source && command.discovery_source !== 'run') parts.push(`kaynak: ${sourceName(command.discovery_source)}`)
  return parts.join(' · ')
}

const portVerificationLabels: Record<PortVerification['status'], string> = {
  pending: 'denetleniyor', verified: 'doğrulandı', preexisting: 'önceden açıktı', unavailable: 'açılmadı', stopped: 'kapandı', still_listening: 'hâlâ dinliyor',
}

const portStateText = (state: string) => state === 'closed' ? 'kapalı' : stateText(state)

function ExpectedPortChip({ port, verification, external }: { port: ExpectedPort; verification?: PortVerification; external: boolean }) {
  const verifiedClosed = verification?.status === 'verified' && verification.current === 'closed'
  const stoppedReopened = verification?.status === 'stopped' && verification.current === 'listening'
  const unavailableNowListening = verification?.status === 'unavailable' && verification.current === 'listening'
  const status = verifiedClosed ? 'verified-closed' : stoppedReopened ? 'stopped-reopened' : unavailableNowListening ? 'unattributed-open' : verification?.status ?? (external ? 'unverified' : 'managed')
  const label = verifiedClosed ? 'doğrulandı · şimdi kapalı' : stoppedReopened ? 'kapanmıştı · şimdi dinliyor' : unavailableNowListening ? 'şimdi dinliyor · sahibi belirsiz' : verification ? portVerificationLabels[verification.status] : external ? 'doğrulanmadı' : ''
  const title = verification
    ? `Önce: ${portStateText(verification.before)}; sonra: ${portStateText(verification.after ?? 'checking')}; şu an: ${portStateText(verification.current ?? verification.after ?? 'unknown')}. ${verification.confidence ? `Güven: ${confidenceName(verification.confidence)}.` : 'Bu komuta atfedilmedi.'}`
    : external ? 'Henüz dış port geçişi gözlenmedi.' : 'Çalışırken yönetilen süreç ağacından doğrulanır.'
  return <span className={cn('inline-flex items-center gap-[5px] rounded-full border border-line bg-chip px-2.5 py-1 text-[12px] leading-[1.35] text-muted [&_small]:border-l [&_small]:border-line-strong [&_small]:pl-[5px] [&_small]:text-[11px]', portTone(status))} title={title}>:{port.port} {port.name}{label && <small>{label}</small>}</span>
}

function TaggedCommandGrid({ commands, collections, busy, accepting, action, recreate, favorite, open, onAddCollection, onAddFromCompose, noun, worktrees }: { worktrees: WorktreeActions; commands: SavedCommand[]; collections?: Collection[]; busy: string; accepting: boolean; action: (command: SavedCommand, a: 'start' | 'stop' | 'restart') => void; recreate: (command: SavedCommand) => void; favorite: (command: SavedCommand) => void; open: (command: SavedCommand) => void; onAddCollection?: () => void; onAddFromCompose?: () => void; noun: 'services' | 'tasks' }) {
  const [selectedTags, setSelectedTags] = useState<string[]>([])
  const [selectedCollection, setSelectedCollection] = useState('all')
  const tags = collectTags(commands)
  const folders = (collections ?? []).filter(item => !item.parent_id).sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0))
  const visible = commands.filter(command => (selectedCollection === 'all' || command.collection_id === selectedCollection) && hasAllTags(command.tags, selectedTags))
  const favorites = visible.filter(command => command.favorite)
  const others = visible.filter(command => !command.favorite)
  const nounText = noun === 'services' ? 'servisler' : 'görevler'
  const groups: [string, SavedCommand[]][] = [['Favoriler', favorites], [favorites.length ? `Diğer ${nounText}` : `Tüm ${nounText}`, others]]
  const collectionPill = 'cursor-pointer rounded-full border border-line bg-surface px-3 py-1 text-[12px] leading-[1.35] font-semibold whitespace-nowrap text-secondary hover:border-line-strong'
  const collectionPillOn = 'border-green-border bg-green-soft text-green-strong hover:border-green-border'
  return <>
    {(onAddFromCompose || onAddCollection) && <PageActions>
      {onAddFromCompose ? <button className={button} data-testid="new-docker-launcher" onClick={onAddFromCompose}><Plus /> Compose dosyasından</button> : null}
      {onAddCollection ? <button className={button} data-testid="add-collection" onClick={onAddCollection}><Plus /> Koleksiyon</button> : null}
    </PageActions>}
    {(folders.length > 0 || tags.length > 0) && <div className="mb-5 flex flex-col gap-2.5">
      {folders.length > 0 && <div className="flex min-w-0 gap-1.5 overflow-x-auto pb-0.5" role="group" aria-label="Koleksiyona göre süz">
        <button type="button" className={cn(collectionPill, selectedCollection === 'all' && collectionPillOn)} onClick={() => setSelectedCollection('all')}>Tümü</button>
        {folders.map(item => <button type="button" className={cn(collectionPill, selectedCollection === item.id && collectionPillOn)} onClick={() => setSelectedCollection(item.id)} key={item.id}>{item.name}</button>)}
      </div>}
      <TagFilter tags={tags} selected={selectedTags} onChange={setSelectedTags} />
    </div>}
    {!visible.length ? <div className={card}><Empty title="Eşleşen komut yok" detail="Bu sayfadaki bütün komutları görmek için etiket ya da koleksiyon süzgecini temizle." /></div> : <div className="flex flex-col gap-5">
      {groups.filter(([, items]) => items.length > 0).map(([title, items]) => <section className="flex flex-col gap-2" key={title}>
        <h2 className="m-0 flex items-center gap-2 px-1 text-[13px] leading-[18px] font-bold tracking-[.04em] text-secondary uppercase">{title} <span className="rounded-full bg-chip px-2 text-[12px] tracking-normal text-secondary">{items.length}</span></h2>
        <div className={cn(card, 'overflow-hidden')}>{items.map(command => <CommandCard key={command.id} command={command} busy={busy === command.id} accepting={accepting} action={a => action(command, a)} recreate={() => recreate(command)} favorite={() => favorite(command)} open={() => open(command)} onTag={tag => setSelectedTags(current => toggleTag(current, tag))} worktrees={worktrees} />)}</div>
      </section>)}
    </div>}
  </>
}

function VisibilityShortcuts({ ownerID, ownerName, visibleIn, workspaceID, projects, onChange, busy, testIdPrefix }: { ownerID?: string; ownerName?: string; visibleIn?: string[]; workspaceID: string | null; projects: Project[]; onChange: (visibleIn: string[]) => void; busy: boolean; testIdPrefix: string }) {
	const others = projects.filter(project => project.id && project.id !== ownerID)
	const listed = new Set(visibleIn ?? [])
	const currentID = workspaceID && workspaceID !== ownerID ? workspaceID : ''
	return <div className="mb-4 rounded-lg border border-line px-3.5 py-3" data-testid={`${testIdPrefix}-visibility`}>
		<p className="mb-2 text-[11px] text-muted">Sahibi: {ownerName ?? 'Atanmamış'}. Kısayollar ortam değişkenlerinin çözümünü değiştirmez.</p>
		{currentID && (listed.has(currentID)
			? <button type="button" className={cn(button, buttonSmall)} data-testid={`${testIdPrefix}-remove-shortcut`} onClick={() => onChange(removeWorkspaceRef(visibleIn, currentID))} disabled={busy}>Kısayolu kaldır</button>
			: <button type="button" className={cn(button, buttonSmall)} data-testid={`${testIdPrefix}-add-shortcut`} onClick={() => onChange(addWorkspaceRef(visibleIn, currentID, ownerID))} disabled={busy}>Bu çalışma alanına ekle</button>)}
		{others.length > 0 && <fieldset className="mt-2 grid gap-1.5 border-0 p-0"><legend className="p-0 text-[12px] font-semibold text-secondary">Şurada da listele</legend>
			{others.map(project => <label className="flex items-center gap-2 text-[11px] text-ink" key={project.id}><input type="checkbox" data-testid={`${testIdPrefix}-visibility-ref-${project.id}`} checked={listed.has(project.id)} onChange={event => onChange(event.target.checked ? addWorkspaceRef(visibleIn, project.id, ownerID) : removeWorkspaceRef(visibleIn, project.id))} disabled={busy} />{project.name}{workspaceKind(project) === 'focus' ? ' (odak)' : ''}</label>)}
		</fieldset>}
	</div>
}

// Kayıtlı komut satırı: yıldız, simge, ad + komut, port ve etiketler, durum, eylemler. Satıra tıklamak ayrıntı çekmecesini açar.
export function CommandCard({ command, action, recreate, favorite, open, busy, accepting, onTag, worktrees }: { command: SavedCommand; action: (a: 'start' | 'stop' | 'restart') => void; recreate?: () => void; favorite: () => void; open: () => void; busy: boolean; accepting: boolean; onTag?: (tag: string) => void; worktrees?: WorktreeActions }) {
	const isRunning = running(command.status)
	const canStop = command.can_stop ?? isRunning
	const activate = (event: React.KeyboardEvent) => { if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); open() } }
	const descLine = shortLine(command.description)
	const tagClass = 'rounded border border-line-soft bg-table px-1.5 text-[11px] leading-[18px] text-muted'
	return <article className="cursor-pointer border-b border-line-soft last:border-b-0 hover:bg-hover focus-visible:bg-hover focus-visible:outline-none" tabIndex={0} onKeyDown={activate} onClick={open} data-testid={`command-card-${command.id}`}>
		<div className="flex flex-wrap items-center gap-x-5 gap-y-2.5 px-5 py-3.5 max-[620px]:px-3.5">
			<div className="flex min-w-0 flex-[999_1_300px] items-start gap-3">
				<span onClick={event => event.stopPropagation()}><IconButton ghost label={`${command.favorite ? 'Favorilerden çıkar' : 'Favorilere ekle'}: ${command.name}`} onClick={favorite} disabled={busy}><Star className={command.favorite ? 'text-amber' : 'text-faint'} fill={command.favorite ? 'currentColor' : 'none'} /></IconButton></span>
				<span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-[7px] border border-line-soft bg-table text-secondary [&_svg]:size-4">{command.kind === 'service' ? <Server /> : <Zap />}</span>
				<div className="flex min-w-0 flex-1 flex-col gap-0.5">
					<h3 className="m-0 truncate text-[15px] leading-[22px] font-bold" title={command.name}>{command.name}</h3>
					{descLine.line && <p className="m-0 truncate text-[13px] leading-[19px] text-secondary">{descLine.line}</p>}
					<div className="catalog-command flex items-start gap-1" onClick={event => event.stopPropagation()}><code className="line-clamp-3 max-h-[4.35em] min-w-0 font-mono text-[12px] leading-[19px] text-secondary [overflow-wrap:anywhere]" title={command.command}>{command.command}</code><CopyButton text={command.command} label="Komutu kopyala" testId={`copy-command-${command.id}`} compact /></div>
					<p className="m-0 truncate font-mono text-[11px] leading-4 text-faint" title={command.cwd}>{command.cwd}</p>
					{command.driver === 'docker' && !!command.containers?.length && <DockerContainerRows containers={command.containers} />}
					<DockerNote note={command.docker_note} />
					{provenance(command) && <small className="mt-1 block text-[11px] text-muted">{provenance(command)}</small>}
				</div>
			</div>
			<div className="ml-auto flex flex-[0_1_auto] flex-wrap items-center gap-x-4 gap-y-2.5 max-[620px]:ml-0">
				<div className="flex w-[220px] max-w-full flex-wrap gap-1 max-[880px]:w-auto">{command.driver === 'docker' ? <span className={chip} data-testid={`docker-chip-${command.id}`}>docker</span> : command.lifecycle_mode === 'external' && <span className={chip}>harici yaşam döngüsü</span>}{command.expected_ports?.map(port => <ExpectedPortChip key={port.port} port={port} verification={command.port_verifications?.find(item => item.port === port.port)} external={command.lifecycle_mode === 'external'} />)}</div>
				<div className="flex w-[140px] max-w-full flex-wrap gap-1 max-[880px]:w-auto">{command.tags?.map(t => onTag ? <button className={cn(tagClass, 'cursor-pointer font-[inherit] hover:border-green-border hover:bg-green-soft hover:text-green-strong')} type="button" key={t} data-testid={`command-tag-${t}`} onClick={event => { event.stopPropagation(); onTag(t) }}>{t}</button> : <span className={tagClass} key={t}>{t}</span>)}</div>
				<span className="flex w-[108px] items-center gap-0.5"><Status value={commandDisplayState(command)} />{(descLine.truncated || command.state_detail) && <InfoTip align="right" label={`${command.name} ayrıntısı`} testId={`command-info-${command.id}`} text={<>{descLine.truncated && command.description}{command.state_detail && <span className={cn('block', descLine.truncated && 'mt-1.5')}>{command.state_detail}</span>}</>} />}</span>
				<div className="flex min-w-[156px] flex-wrap justify-end gap-1.5" onClick={event => event.stopPropagation()}>{command.worktree && worktrees && <button data-testid={`worktree-start-${command.id}`} className={cn(button, buttonSmall)} onClick={() => worktrees.start(command)} disabled={!accepting}><GitBranch /> Worktree'den başlat</button>}{command.status === 'stopping' ? <button className={cn(button, buttonSmall, buttonDanger)} disabled><RefreshCw /> Durduruluyor…</button> : canStop ? <>
					<button data-testid={`stop-command-${command.id}`} className={cn(button, buttonSmall, buttonDanger)} onClick={() => action('stop')} disabled={busy}><Square /> Durdur</button>
					<button data-testid={`restart-command-${command.id}`} className={cn(button, buttonSmall)} onClick={() => action('restart')} disabled={busy || !accepting}><RotateCcw /> Yeniden başlat</button>
					{recreate && !!command.docker?.compose_services?.length && <IconButton ghost testId={`recreate-command-${command.id}`} label="Yeniden oluştur (compose değişikliklerini uygula)" onClick={recreate} disabled={busy || !accepting}><RefreshCcwDot /></IconButton>}
				</> : <button data-testid={`start-command-${command.id}`} className={cn(button, buttonSmall, 'border-green-border bg-green-soft text-green-strong hover:border-accent hover:bg-green-soft')} onClick={() => action('start')} disabled={busy || !accepting}><Play /> {command.kind === 'task' ? 'Çalıştır' : 'Başlat'}</button>}</div>
			</div>
		</div>
		{worktrees && <WorktreeRunRows command={command} runs={worktrees.runs} commands={worktrees.commands} busy={worktrees.busy} accepting={accepting} onStop={worktrees.stop} onRestart={worktrees.restart} />}
	</article>
}

// Üye durumuna göre rozet noktası: çalışan yeşil, başlayan/kısmi sarı, hatalı kırmızı, diğerleri gri.
const memberDotTone = (state: string) => ['running', 'ready', 'listening', 'external_verified'].includes(state) ? 'bg-accent' : ['failed', 'killed', 'unhealthy'].includes(state) ? 'bg-red' : ['starting', 'stopping', 'waiting', 'checking', 'partial', 'degraded', 'restarting'].includes(state) ? 'bg-amber' : 'bg-faint'

function StackCard({ stack, commands, workspaceID, action, favorite, remove, open, openGraph, busy, accepting }: { stack: Stack; commands: SavedCommand[]; workspaceID: string | null; action: (a: 'start' | 'stop' | 'restart') => void; favorite: () => void; remove: () => void; open: () => void; openGraph?: () => void; busy: boolean; accepting: boolean }) {
  const members = stack.members ?? stack.commands ?? []
  const isRunning = running(stack.status) || stack.status === 'partial'
  const activate = (event: React.KeyboardEvent) => { if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); open() } }
  const origin = workspaceID ? visibilityOrigin(stack.project_id, workspaceID) : 'owned'
  const foreign = foreignMemberCount(stack, commands)
  const upCount = stack.running_count ?? members.filter(m => running(m.status)).length
  const totalCount = stack.total_count ?? members.length
  const partial = upCount > 0 && upCount < totalCount
  const stackLine = shortLine(stack.description)
  // Kartta tek satır kalır; tam açıklama ve ekleyen ⓘ içindedir.
  const stackTip = stackLine.truncated || stack.created_by ? <>{stack.description}{stack.created_by && <span className="mt-1 block text-[12px] text-muted">Ekleyen: {sourceName(stack.created_by)}</span>}</> : null
  const memberChip = 'inline-flex h-7 max-w-full min-w-0 items-center gap-1.5 rounded-md border border-line-soft bg-raised px-2.5 text-[12px] font-semibold text-strong'
  const memberTag = 'text-[10px] font-bold tracking-[.04em] text-blue-text uppercase not-italic'
  return <article className={cn(card, 'stack-card flex min-w-0 cursor-pointer flex-col gap-3 px-[18px] py-4 transition-[border-color] duration-150 hover:border-line-strong focus-visible:border-line-strong', partial && 'border-amber-border')} tabIndex={0} onKeyDown={activate} onClick={open} data-testid={`stack-card-${stack.id}`}>
    <div className="flex items-start gap-2.5">
      <span className="-mt-0.5 -ml-1.5 shrink-0" onClick={event => event.stopPropagation()}><IconButton ghost label={`${stack.favorite ? 'Favorilerden çıkar' : 'Favorilere ekle'}: ${stack.name}`} pressed={!!stack.favorite} onClick={favorite} disabled={busy}><Star className={stack.favorite ? 'text-amber' : ''} fill={stack.favorite ? 'currentColor' : 'none'} /></IconButton></span>
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5"><h3 className="m-0 text-[16px] leading-[22px] font-bold">{stack.name}</h3><EnvBadge stack={stack} />{origin === 'referenced' && <span className="inline-flex items-center rounded bg-chip px-1.5 text-[11px] leading-[18px] font-bold tracking-[.04em] text-secondary">KISAYOL</span>}{stackTip && <InfoTip text={stackTip} label={`${stack.name} açıklaması`} testId={`stack-info-${stack.id}`} />}</div>
        {stackLine.line && <p className="m-0 truncate text-[13px] leading-[19px] text-muted" data-testid={`stack-line-${stack.id}`}>{stackLine.line}</p>}
        {foreign > 0 && <small className="text-[12px] text-muted" data-testid={`stack-foreign-${stack.id}`}>Başka çalışma alanlarından {foreign} üye</small>}
      </div>
      <div className="flex shrink-0 flex-col items-end"><strong className={cn('font-mono text-[18px] leading-6 font-extrabold', upCount > 0 ? 'text-green-strong' : 'text-secondary')}>{upCount}/{totalCount}</strong><span className="text-[11px] leading-4 text-faint">çalışıyor</span></div>
    </div>
    {totalCount > 0 && <div className="flex gap-[3px]" aria-hidden="true">{Array.from({ length: totalCount }, (_, index) => <span key={index} className={cn('h-1.5 flex-1 rounded-[3px]', index < upCount ? 'bg-accent' : partial ? 'bg-amber-border' : 'bg-line')} />)}</div>}
    <div className="flex flex-wrap gap-1.5">
      {members.slice(0, STACK_CARD_MEMBERS).map(m => {
        const command = m.command ?? commands.find(item => item.id === m.command_id)
        const external = (m.lifecycle_mode ?? command?.lifecycle_mode) === 'external'
        const docker = command?.driver === 'docker'
        const state = memberDisplayState(m, command)
        const name = m.name ?? command?.name ?? m.command_id
        return <span className={cn(memberChip, docker && 'border-blue-border')} key={m.command_id} title={`${name}: ${stateText(state)}`}>
          <i className={cn('size-[7px] shrink-0 rounded-full', memberDotTone(state))} aria-hidden="true" />
          <span className="min-w-0 truncate">{name}</span>
          <span className="sr-only">{stateText(state)}</span>
          {external && <em className={memberTag}>Harici</em>}
          {docker && <em className={memberTag} data-testid={`stack-member-docker-${m.command_id}`}>Docker</em>}
        </span>
      })}
      {members.length > STACK_CARD_MEMBERS && <span className="inline-flex h-7 items-center px-2.5 text-[12px] font-semibold text-blue-text" data-testid={`stack-more-${stack.id}`}>+{members.length - STACK_CARD_MEMBERS} daha</span>}
    </div>
    <footer className="mt-auto flex flex-wrap items-center gap-1.5 border-t border-line-soft pt-3" onClick={event => event.stopPropagation()}>
      <button type="button" data-testid={`delete-stack-${stack.id}`} className={cn(iconButtonGhost, 'hover:bg-red-soft hover:text-red-text')} onClick={remove} disabled={busy || isRunning} aria-label={`Sil: ${stack.name}`} title={isRunning ? 'Silmeden önce yığının bütün üyelerini durdur' : `Sil: ${stack.name}`}><Trash2 /></button>
      <span className="flex-1" />
      {openGraph && <button type="button" data-testid={`stack-graph-open-${stack.id}`} className={cn(button, buttonSmall, 'min-w-0')} onClick={openGraph} title={`${stack.name} başlatma sırası grafı`}><Network /> Graf</button>}
      {isRunning && <><button data-testid={`stop-stack-${stack.id}`} className={cn(button, buttonSmall, buttonDanger, 'min-w-0')} onClick={() => action('stop')} disabled={busy}><Square /> Tümünü durdur</button><button type="button" data-testid={`restart-stack-${stack.id}`} className={iconButton} aria-label={`Tümünü yeniden başlat: ${stack.name}`} title="Tümünü yeniden başlat" onClick={() => action('restart')} disabled={busy || !accepting}><RotateCcw /></button></>}
      <button data-testid={`start-stack-${stack.id}`} className={cn(button, buttonSmall, 'min-w-0', partial ? buttonPrimary : buttonCopied)} onClick={() => action('start')} disabled={busy || !accepting}><Play /> {isRunning ? 'Eksikleri başlat' : 'Tümünü başlat'}</button>
    </footer>
  </article>
}


function PromoteDialog({ run, projects, collections, close, submit, createProject, createCollection, busy }: { run: Run; projects: Project[]; collections: Collection[]; close: () => void; submit: (input: PromoteRunInput) => void; createProject: (input: ProjectInput) => Promise<Project>; createCollection: (input: CollectionInput) => Promise<Collection>; busy: boolean }) {
  const [name, setName] = useState(run.label || run.command)
  const [projectID, setProjectID] = useState(run.project_id ?? projects[0]?.id ?? '')
  const [collectionID, setCollectionID] = useState('')
  const [kind, setKind] = useState<'service' | 'task'>(run.kind === 'service' || run.kind === 'task' ? run.kind : running(run.status) ? 'service' : 'task')
  const [tags, setTags] = useState('')
  const [favorite, setFavorite] = useState(false)
  const [ports, setPorts] = useState<number[]>([])
  const [projectCreator, setProjectCreator] = useState(false)
  const [collectionCreator, setCollectionCreator] = useState(false)
  const pathParts = run.cwd.replace(/\/+$/, '').split('/').filter(Boolean)
  const [projectName, setProjectName] = useState(pathParts[pathParts.length - 1] || run.label || 'Proje')
  const [projectRoot, setProjectRoot] = useState(run.cwd)
  const [collectionName, setCollectionName] = useState('')
  const [createdProjects, setCreatedProjects] = useState<Project[]>([])
  const [createdCollections, setCreatedCollections] = useState<Collection[]>([])
  const [creating, setCreating] = useState<'project' | 'collection' | ''>('')
  const [createError, setCreateError] = useState('')
  const observed = run.listeners ?? []
  const allProjects = [...projects, ...createdProjects.filter(created => !projects.some(project => project.id === created.id))]
  const allCollections = [...collections, ...createdCollections.filter(created => !collections.some(collection => collection.id === created.id))]
  const eligibleCollections = allCollections.filter(item => item?.id && item?.name && (item.project_id ?? '') === projectID)
  const togglePort = (port: number) => setPorts(current => current.includes(port) ? current.filter(value => value !== port) : [...current, port])
  const save = (event: React.FormEvent) => { event.preventDefault(); submit({ name: name.trim(), project_id: projectID || undefined, collection_id: collectionID || undefined, kind, tags: tags.split(',').map(value => value.trim()).filter(Boolean), favorite, expected_ports: observed.filter(item => ports.includes(item.port)).map(item => ({ port: item.port, name: item.name, protocol: item.protocol })) }) }
  const addProject = async () => {
    if (!projectName.trim() || !projectRoot.trim()) return
    setCreating('project'); setCreateError('')
    try {
      const existing = allProjects.find(project => project.root_path === projectRoot.trim())
      const created = existing ?? await createProject({ name: projectName.trim(), root_path: projectRoot.trim() })
      setCreatedProjects(current => current.some(project => project.id === created.id) ? current : [...current, created])
      setProjectID(created.id); setCollectionID(''); setProjectCreator(false)
    } catch (error) { setCreateError(error instanceof Error ? error.message : 'Proje oluşturulamadı') }
    finally { setCreating('') }
  }
  const addCollection = async () => {
    if (!collectionName.trim()) return
    setCreating('collection'); setCreateError('')
    try {
      const existing = eligibleCollections.find(collection => collection.name.toLowerCase() === collectionName.trim().toLowerCase())
      const created = existing ?? await createCollection({ name: collectionName.trim(), project_id: projectID || undefined })
      setCreatedCollections(current => current.some(collection => collection.id === created.id) ? current : [...current, created])
      setCollectionID(created.id); setCollectionName(''); setCollectionCreator(false)
    } catch (error) { setCreateError(error instanceof Error ? error.message : 'Koleksiyon oluşturulamadı') }
    finally { setCreating('') }
  }
  return <><button className={modalScrim} aria-label="Komut kaydetmeyi iptal et" onClick={close} /><form className={cn(modalShell, 'w-[min(540px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="promote-title" onSubmit={save} data-testid="promote-modal"><ModalClose /><span className={cn(modalIcon, modalIconSafe)}><BookmarkPlus /></span><h2 className={modalTitle} id="promote-title">Çalıştırmayı kayıtlı komut yap</h2><p className="my-3.5 flex flex-col gap-[5px] rounded-md border border-line bg-inset p-2.5 [&_code]:font-mono [&_code]:text-[12px] [&_code]:text-strong [&_span]:text-[12px] [&_span]:text-faint"><code>{run.command}</code><span>{run.cwd}</span></p><label className={modalLabel}>Ad<input className={modalControl} autoFocus value={name} onChange={event => setName(event.target.value)} required /></label>
    <div className={formRow}><div className={fieldBlock}><div className={fieldHeading}><span>Proje</span><button type="button" className={inlineAdd} onClick={() => { setProjectCreator(value => !value); setCollectionCreator(false); setCreateError('') }}><Plus /> Yeni proje</button></div><select className={modalControl} aria-label="Proje" value={projectID} onChange={event => { setProjectID(event.target.value); setCollectionID(''); setCollectionCreator(false) }}>{productWorkspaces(allProjects).filter(project => project?.id).map(project => <option value={project.id} key={project.id}>{project.name || 'Adsız proje'}</option>)}</select><small>Komutun ait olduğu çalışma alanı ve kök klasör. Odak çalışma alanları komut sahibi olamaz.</small></div><label className={modalLabel}>Tür<select className={modalControl} aria-label="Tür" value={kind} onChange={event => setKind(event.target.value as 'service' | 'task')}><option value="service">Servis</option><option value="task">Görev</option></select></label></div>
    {projectCreator && <div className={inlineCreate} data-testid="inline-project-create"><strong>Yeni proje</strong><label>Proje adı<input className={modalControl} aria-label="Yeni proje adı" value={projectName} onChange={event => setProjectName(event.target.value)} /></label><label>Kök klasör<input className={modalControl} aria-label="Yeni proje kökü" value={projectRoot} onChange={event => setProjectRoot(event.target.value)} /></label><small>Komutun klasörü otomatik doldurulur.</small><div><button type="button" className={cn(button, buttonSmall)} onClick={() => setProjectCreator(false)}>Vazgeç</button><button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid="create-project-inline" onClick={addProject} disabled={creating === 'project' || !projectName.trim() || !projectRoot.trim()}>{creating === 'project' ? 'Oluşturuluyor…' : 'Oluştur ve seç'}</button></div></div>}
    <div className={fieldBlock}><div className={fieldHeading}><span>Koleksiyon</span><button type="button" className={inlineAdd} onClick={() => { setCollectionCreator(value => !value); setProjectCreator(false); setCreateError('') }}><Plus /> Yeni koleksiyon</button></div><select className={modalControl} aria-label="Koleksiyon" value={collectionID} onChange={event => setCollectionID(event.target.value)}><option value="">Proje kökü (koleksiyonsuz)</option>{eligibleCollections.map(collection => <option value={collection.id} key={collection.id}>{collection.name || 'Adsız koleksiyon'}</option>)}</select><small>{allProjects.find(item => item.id === projectID)?.name || 'Seçili proje'} içinde isteğe bağlı klasör, ör. Servisler, Testler ya da Derleme.</small></div>
    {collectionCreator && <div className={cn(inlineCreate, '!grid-cols-1')} data-testid="inline-collection-create"><strong>{allProjects.find(project => project.id === projectID)?.name || 'Seçili proje'} içinde yeni koleksiyon</strong><label>Koleksiyon adı<input className={modalControl} aria-label="Yeni koleksiyon adı" placeholder="Geliştirme, Testler, İç servisler…" value={collectionName} onChange={event => setCollectionName(event.target.value)} /></label><div><button type="button" className={cn(button, buttonSmall)} onClick={() => setCollectionCreator(false)}>Vazgeç</button><button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid="create-collection-inline" onClick={addCollection} disabled={creating === 'collection' || !collectionName.trim()}>{creating === 'collection' ? 'Oluşturuluyor…' : 'Oluştur ve seç'}</button></div></div>}
    {createError && <p className={inlineError} role="alert">{createError}</p>}
    <label className={modalLabel}>Etiketler<input className={modalControl} aria-label="Etiketler" placeholder="internal, backend" value={tags} onChange={event => setTags(event.target.value)} /></label>
    {!!observed.length && <fieldset className="mt-4 rounded-md border border-line p-2.5"><legend className="px-[5px] text-[12px] text-ink">Gözlenen portlar: isteğe bağlı öneriler</legend><p className="mb-2 text-[12px] leading-[1.5] text-faint">Portlar kendiliğinden seçilmez. Yalnız bu komutun beklemesi gereken kalıcı portları ekle.</p>{observed.map(port => <label className="grid cursor-pointer grid-cols-[auto_50px_1fr] items-center gap-2 border-t border-line px-1 py-2 text-[12px]" key={port.port}><input type="checkbox" checked={ports.includes(port.port)} onChange={() => togglePort(port.port)} /><span className="font-mono text-[12px]">:{port.port}</span><small className="text-faint">{port.name ?? port.protocol ?? 'dinleyici'}</small></label>)}</fieldset>}
    <label className="mt-3 flex cursor-pointer flex-row items-center gap-2 text-[12px] text-muted [&_svg]:size-3.5 [&_svg]:text-amber"><input type="checkbox" checked={favorite} onChange={event => setFavorite(event.target.checked)} /><Star /> Favorilere sabitle</label><footer className={modalFoot}><button type="button" className={button} onClick={close} disabled={busy}>Vazgeç</button><button className={cn(button, buttonPrimary)} data-testid="confirm-promote" disabled={busy || !!creating || !name.trim()}><Save /> {busy ? 'Kaydediliyor…' : 'Komutu kaydet'}</button></footer></form></>
}

function CollectionDialog({ project, close, submit, busy }: { project?: Project; close: () => void; submit: (name: string) => void; busy: boolean }) {
  const [name, setName] = useState('')
  return <><button className={modalScrim} aria-label="Koleksiyonu iptal et" onClick={close} /><form className={cn(modalShell, 'w-[min(540px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="collection-title" onSubmit={event => { event.preventDefault(); submit(name.trim()) }}><ModalClose /><span className={cn(modalIcon, modalIconSafe)}><Layers3 /></span><h2 className={modalTitle} id="collection-title">Yeni koleksiyon</h2><p className={modalCopy}>{project?.name ?? 'Seçili proje'} içinde tek düzey.</p><label className={modalLabel}>Ad<input className={modalControl} autoFocus value={name} onChange={event => setName(event.target.value)} required /></label><footer className={modalFoot}><button type="button" className={button} onClick={close}>Vazgeç</button><button className={cn(button, buttonPrimary)} data-testid="confirm-collection" disabled={busy || !name.trim()}><Plus /> Oluştur</button></footer></form></>
}

function ParameterDialog({ request, close }: { request: ParameterRequest; close: () => void }) {
  const fieldKey = (command: SavedCommand, parameter: CommandParameter) => command.id + ':' + parameter.key
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(request.commands.flatMap(command => (command.parameters ?? []).flatMap(parameter => {
    const initial = parameter.default ?? (parameter.type === 'boolean' ? 'false' : '')
    return initial !== '' || parameter.type === 'boolean' ? [[fieldKey(command, parameter), initial]] : []
  }))))
  const [validation, setValidation] = useState('')
  const setValue = (key: string, value: string) => setValues(current => ({ ...current, [key]: value }))
  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    const payload: Record<string, Record<string, string>> = {}
    for (const command of request.commands) {
      for (const parameter of command.parameters ?? []) {
        const value = values[fieldKey(command, parameter)]
        if (parameter.required && (value === undefined || value === '')) {
          setValidation(parameter.label + ' gerekli.')
          return
        }
        if (value !== undefined && (value !== '' || parameter.type === 'boolean')) {
          payload[command.id] ??= {}
          payload[command.id][parameter.key] = value
        }
      }
    }
    setValidation('')
    close()
    request.submit(payload)
  }
  return <><button className={modalScrim} aria-label="Çalışma girdisini iptal et" onClick={close} /><form className={cn(modalShell, 'w-[min(560px,calc(100vw-28px))]')} role="dialog" aria-modal="true" aria-labelledby="parameter-title" data-testid="parameter-dialog" onSubmit={submit}><ModalClose /><span className={cn(modalIcon, modalIconSafe)}><Terminal /></span><h2 className={modalTitle} id="parameter-title">{request.title}</h2><p className={modalCopy}>Bu çalıştırma için değerleri gir. Gizli alanlar doğrudan alt sürece gider; kayıtlı komuta, çalıştırmaya, geçmişe, veritabanına ya da günlüklere yazılmaz.</p><div className="mt-4 grid gap-3">{request.commands.map(command => <fieldset className="m-0 grid gap-3 rounded-lg border border-line p-3.5" key={command.id}><legend className="px-1.5 text-[11px] font-bold text-strong">{command.name}</legend>{command.parameters?.map(parameter => <ParameterField key={parameter.key} id={fieldKey(command, parameter)} parameter={parameter} value={values[fieldKey(command, parameter)] ?? ''} onChange={value => setValue(fieldKey(command, parameter), value)} />)}</fieldset>)}</div>{validation && <p className={inlineError} role="alert">{validation}</p>}<div className="mt-3.5 flex items-center gap-[7px] rounded-[7px] border border-green-border bg-green-soft px-[11px] py-[9px] text-[12px] text-green-strong [&_svg]:size-[13px]"><Check /> Değerler yalnız bu başlatma için tutulur. AgentShell yeniden başlatırken onları tekrar kullanmaz.</div><footer className={modalFoot}><button type="button" className={button} onClick={close}>Vazgeç</button><button className={cn(button, buttonPrimary)} data-testid="submit-parameters"><Play /> Devam et</button></footer></form></>
}

function StackDialog({ commands, projects, collections, selectedProject, close, submit, busy }: { commands: SavedCommand[]; projects: Project[]; collections: Collection[]; selectedProject?: string; close: () => void; submit: (input: StackInput) => void; busy: boolean }) {
	const products = productWorkspaces(projects)
	const current = projects.find(item => item.id === selectedProject)
	const defaultOwner = workspaceKind(current) === 'focus' ? (products[0]?.id || '') : (selectedProject || products[0]?.id || '')
	const [name, setName] = useState('')
	const [description, setDescription] = useState('')
	const [projectID, setProjectID] = useState(defaultOwner)
	const [collectionID, setCollectionID] = useState('')
	const [selected, setSelected] = useState<string[]>([])
	const eligible = commands
	const eligibleCollections = collections.filter(collection => (collection.project_id ?? '') === projectID && !collection.parent_id)
	const workspaceName = (id?: string) => projects.find(item => item.id === id)?.name ?? 'Atanmamış'
	const toggle = (id: string) => setSelected(current => current.includes(id) ? current.filter(value => value !== id) : [...current, id])
	const save = (event: React.FormEvent) => {
		event.preventDefault()
		const byID = new Map(commands.map(command => [command.id, command]))
		const visible_in = workspaceKind(current) === 'focus' && selectedProject && selectedProject !== projectID ? [selectedProject] : undefined
		submit({ name: name.trim(), description: description.trim() || undefined, project_id: projectID || undefined, visible_in, collection_id: collectionID || undefined, start_strategy: 'parallel', failure_policy: 'stop', members: selected.map((commandID, position) => {
			const command = byID.get(commandID)
			return { command_id: commandID, position, depends_on: [], wait_for: command?.kind === 'task' ? 'exit' : command?.expected_ports?.length ? 'ready' : 'spawn', wait_timeout_ms: 30000 }
		}) })
	}
	return <><button className={modalScrim} aria-label="Yeni yığını iptal et" onClick={close} /><form className={cn(modalShell, 'w-[min(540px,calc(100vw-28px))] [&>p]:text-[11px] [&>p]:leading-[1.6] [&>p]:text-muted [&>label]:mt-3 [&>label]:flex [&>label]:flex-col [&>label]:gap-1.5 [&>label]:text-[12px] [&>label]:text-muted [&>label>input]:h-9 [&>label>input]:rounded-md [&>label>input]:border [&>label>input]:border-line-strong [&>label>input]:bg-subtle [&>label>input]:px-2.5 [&>label>input]:text-strong [&>label>input]:outline-none [&>div_label]:mt-3 [&>div_label]:flex [&>div_label]:flex-col [&>div_label]:gap-1.5 [&>div_label]:text-[12px] [&>div_label]:text-muted [&>div_select]:h-9 [&>div_select]:rounded-md [&>div_select]:border [&>div_select]:border-line-strong [&>div_select]:bg-subtle [&>div_select]:px-2.5 [&>div_select]:text-strong [&_footer]:mt-[22px] [&_footer]:flex [&_footer]:justify-end [&_footer]:gap-2')} role="dialog" aria-modal="true" aria-labelledby="stack-create-title" data-testid="stack-create-dialog" onSubmit={save}><ModalClose /><span className={cn(modalIcon, modalIconSafe)}><Boxes /></span><h2 className={modalTitle} id="stack-create-title">Yeni yığın</h2><p>Önce komutları seç, sonra bağımlılık grafını Orkestrasyon düzenleyicisinde kur. Komutlar başka bir çalışma alanına ait olabilir.</p><label>Ad<input autoFocus value={name} onChange={event => setName(event.target.value)} placeholder="Yerel uygulama" required /></label><label>Açıklama<input value={description} onChange={event => setDescription(event.target.value)} placeholder="Veritabanı, API ve arayüz" /></label><div className={formRow}><label>Sahip çalışma alanı<select aria-label="Yığın projesi" value={projectID} onChange={event => { setProjectID(event.target.value); setCollectionID('') }}>{products.map(project => <option key={project.id} value={project.id}>{project.name}</option>)}</select></label><label>Koleksiyon<select aria-label="Yığın koleksiyonu" value={collectionID} onChange={event => setCollectionID(event.target.value)}><option value="">Proje kökü</option>{eligibleCollections.map(collection => <option key={collection.id} value={collection.id}>{collection.name}</option>)}</select></label></div>{workspaceKind(current) === 'focus' && selectedProject && <p className="inline-note">Bu yığının sahibi bir ürün çalışma alanı olacak. {current?.name} içinde bir kısayol görünür.</p>}<fieldset className={stackCommandPicker}><legend>Kayıtlı komutlar</legend>{eligible.length ? eligible.map(command => <label key={command.id}><input type="checkbox" checked={selected.includes(command.id)} onChange={() => toggle(command.id)} /><span><strong>{command.name}</strong><small>{kindName(command.kind)} · {workspaceName(command.project_id)} · {command.expected_ports?.length ? `${command.expected_ports.map(port => `:${port.port}`).join(', ')} hazır olunca` : command.kind === 'task' ? 'bitmesi beklenir' : 'başlaması beklenir'}</small></span></label>) : <p>Kayıtlı komut yok.</p>}</fieldset><footer><button type="button" className={button} onClick={close}>Vazgeç</button><button className={cn(button, buttonPrimary)} data-testid="confirm-stack-create" disabled={busy || !name.trim() || selected.length === 0 || !projectID}><Plus /> {busy ? 'Oluşturuluyor…' : `${selected.length} üyeyle oluştur`}</button></footer></form></>
}

function PromotionReceipt({ result, project, onView, close }: { result: PromoteRunResult; project?: Project; onView: () => void; close: () => void }) {
  return <div className="fixed bottom-[18px] left-1/2 z-[60] flex min-w-[430px] max-w-[calc(100vw-28px)] -translate-x-1/2 items-center gap-[11px] rounded-lg border border-green-border bg-green-soft p-[11px] shadow-[0_16px_50px_var(--shadow-color-strong)] max-[620px]:bottom-2.5 max-[620px]:w-[calc(100vw-20px)] max-[620px]:min-w-0" role="status" data-testid="promotion-receipt"><span className="flex size-[31px] items-center justify-center rounded-full bg-green-soft text-green [&_svg]:size-[15px]"><Check /></span><div className="flex-1"><strong className="text-[11px]">{result.action === 'reused' ? 'Var olan komut kullanıldı' : 'Komut kaydedildi'}</strong><p className="mt-1 mb-0 text-[12px] text-muted">{result.command.name}{project ? ` · ${project.name}` : ''}</p></div><button className={cn(button, buttonSmall, 'max-[620px]:!w-[34px] max-[620px]:!px-0 max-[620px]:!text-[0px]')} onClick={onView}>Çalışma alanını aç <ArrowRight /></button><IconButton label="Bildirimi kapat" onClick={close}><X /></IconButton></div>
}

function RunLogPanel({ api, runs, runID, setRunID, testId, hideRunSelect = false, emptyDetail = 'stdout ve stderr çıktısını burada görmek için bu komutu başlat.' }: { api: AgentShellApi; runs: Run[]; runID: string; setRunID: (id: string) => void; testId: string; hideRunSelect?: boolean; emptyDetail?: string }) {
  const [content, setContent] = useState('Birleşik çıktıyı görmek için bir çalıştırma seç.')
  const [stderr, setStderr] = useState('')
  const [lessons, setLessons] = useState<KnownError[]>()
  const [logFilter, setLogFilter] = useState<LogFilter>('all')
  const [loading, setLoading] = useState(false)
  const [refreshToken, setRefreshToken] = useState(0)
  const [follow, setFollow] = useState(true)
  const terminal = useRef<HTMLPreElement>(null)
  const selectedRun = runs.find(run => run.id === runID)
  const live = !!selectedRun && running(selectedRun.status)

  useEffect(() => {
    setLessons(undefined)
    if (!runID) {
      setContent('Birleşik çıktıyı görmek için bir çalıştırma seç.')
      setStderr('')
      return
    }
    let cancelled = false
    let first = true
    const load = async () => {
      if (first) setLoading(true)
      try {
        const [result, errorResult] = await Promise.all([api.getLogs(runID), api.getLogs(runID, 'stderr').catch(() => ({ content: '' }))])
        if (!cancelled) { setContent(result.content); setStderr(errorResult.content); setLessons(result.lessons) }
      } catch (error) {
        if (!cancelled) { setContent(`Günlükler yüklenemedi: ${error instanceof Error ? error.message : 'Bilinmeyen hata'}`); setStderr('') }
      } finally { if (!cancelled) setLoading(false); first = false }
    }
    setContent('')
    setStderr('')
    load()
    const timer = live ? window.setInterval(load, 1200) : undefined
    return () => { cancelled = true; if (timer) window.clearInterval(timer) }
  }, [api, runID, live, refreshToken])

  useEffect(() => {
    if (follow && terminal.current) terminal.current.scrollTop = terminal.current.scrollHeight
  }, [content, stderr, logFilter, follow])

  if (!runs.length) return <Empty title="Henüz çalıştırma yok" detail={emptyDetail} />
  const errorCount = classifiedLogLines(content, stderr).filter(line => line.error).length
  return <div className="min-w-0">
    <div className="mb-2.5 flex items-end justify-between gap-2.5 max-[620px]:flex-col max-[620px]:items-stretch">
      {!hideRunSelect && <label className="m-0 flex min-w-0 flex-1 flex-col gap-1.5 text-[12px] text-muted">Çalıştırma<select className="h-9 rounded-md border border-line-strong bg-surface px-[9px] text-[13px] text-strong" value={runID} onChange={event => setRunID(event.target.value)}><option value="">Bir çalıştırma seç</option>{runs.map(run => <option key={run.id} value={run.id}>{new Date(run.created_at ?? run.started_at ?? Date.now()).toLocaleString('tr-TR')} · {actionName(run.lifecycle_action ?? 'run')} · {stateLabel(run.status)}{run.worktree ? ` · ${run.worktree.branch}` : ''}</option>)}</select></label>}
      <div className="ml-auto flex items-center gap-1.5 max-[620px]:ml-0 max-[620px]:justify-end"><span className={cn('flex items-center gap-[5px] text-[11px] whitespace-nowrap text-faint [&_i]:size-1.5 [&_i]:rounded-full [&_i]:bg-current', live && 'font-semibold text-green')}><i />{live ? 'Canlı' : 'Kayıtlı çıktı'}</span><button className={cn(button, buttonSmall, 'min-h-7 px-2 text-[12px] [&_svg]:size-3 [&_svg]:rotate-90')} aria-pressed={follow} onClick={() => setFollow(value => !value)}><ArrowRight /> İzle</button><IconButton className="!size-7" label="Günlükleri yenile" onClick={() => setRefreshToken(value => value + 1)}><RefreshCw /></IconButton><CopyButton named small text={content && content !== 'Birleşik çıktıyı görmek için bir çalıştırma seç.' && !content.startsWith('Günlükler yüklenemedi:') ? displayedLogText(content, stderr, logFilter) : ''} label="Günlükleri kopyala" testId={`copy-logs-${testId}`} /></div>
    </div>
    <LessonNotes lessons={lessons} />
    <LogFilterControls className="mb-2.5" value={logFilter} setValue={setLogFilter} errors={errorCount} />
    {loading && !content ? <pre ref={terminal} className={logView} data-testid={testId}>Günlükler yükleniyor…</pre> : content ? <LogOutput content={content} stderr={stderr} filter={logFilter} elementRef={terminal} testId={testId} /> : <pre ref={terminal} className={logView} data-testid={testId}>Bu çalıştırma çıktı üretmedi.</pre>}
  </div>
}

function ChecksPanel({ checks, commands, httpRequests, api, run, busy, accepting, refresh, onEmpty, hideList = false, initialView = 'request' }: { checks: CheckDefinition[]; commands: SavedCommand[]; httpRequests?: HTTPRequest[]; api: AgentShellApi; run: (check: CheckDefinition, draft?: Partial<CheckInput>) => void; busy: string; accepting: boolean; refresh: () => Promise<void>; onEmpty: () => void; hideList?: boolean; initialView?: CheckDetailView }) {
	const [selectedID, setSelectedID] = useState(checks[0]?.id ?? '')
	const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set())
	const [detailView, setDetailView] = useState<CheckDetailView>(initialView)
	const [runs, setRuns] = useState<Record<string, Run[]>>({})
	const [runID, setRunID] = useState('')
	const [error, setError] = useState('')
	const [draftError, setDraftError] = useState('')
	const [saving, setSaving] = useState('')
	const [deleteConfirm, setDeleteConfirm] = useState(false)
	const [selectedTags, setSelectedTags] = useState<string[]>([])
	const listed = checks.filter(check => hasAllTags(check.tags, selectedTags))
	const selected = checks.find(check => check.id === selectedID) ?? listed[0] ?? checks[0]
	const [draft, setDraft] = useState<CheckDraft>(() => selected ? checkDraft(selected) : { name: '', description: '', kind: 'http', commandID: '', method: 'GET', url: '', scope: 'local', headers: '{}', body: '', expectedStatus: '200', bodyContains: '', assertions: [], timeoutMS: '10000', trigger: 'manual', tags: '' })
	const runSignature = checks.map(check => `${check.id}:${check.last_run?.id ?? ''}:${check.last_run?.status ?? ''}`).join('|')
	useEffect(() => {
		if (!selected) return
		setDraft(checkDraft(selected))
		setDraftError('')
		setDeleteConfirm(false)
		setDetailView(initialView)
	}, [selected?.id, initialView])
	useEffect(() => {
		if (!selected) return
		let cancelled = false
		setError('')
		api.getCheckRuns(selected.id).then(history => {
			if (cancelled) return
			setRuns(current => ({ ...current, [selected.id]: history }))
			setRunID(current => history.some(item => item.id === current) ? current : history[0]?.id ?? '')
		}).catch(reason => { if (!cancelled) setError(reason instanceof Error ? reason.message : 'Testin çalıştırmaları yüklenemedi') })
		return () => { cancelled = true }
	}, [api, selected?.id, runSignature])
	if (!selected) return null
	const history = runs[selected.id] ?? (selected.last_run ? [selected.last_run] : [])
	const selectedCommand = commands.find(item => item.id === selected.command_id)
	const allCollapsed = checks.every(check => collapsed.has(check.id))
	const eligibleTasks = commands.filter(command => command.kind === 'task' && command.lifecycle_mode !== 'external' && !(selected.owner_type === 'command' && selected.owner_id === command.id))
	const selectCheck = (check: CheckDefinition, view: CheckDetailView = 'request') => { setSelectedID(check.id); setDetailView(view); setDeleteConfirm(false) }
	const execute = (check: CheckDefinition, input?: Partial<CheckInput>) => { selectCheck(check, 'response'); run(check, input) }
	const toggle = (id: string) => setCollapsed(current => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next })
	const toggleAll = () => setCollapsed(allCollapsed ? new Set() : new Set(checks.map(check => check.id)))
	const saveCopy = async () => {
		setDraftError('')
		setSaving('copy')
		try {
			const input = checkInput(selected, draft, 'User')
			const saved = await api.createCheck(input)
			await refresh()
			setSelectedID(saved.id)
			setDraft(checkDraft(saved))
			setDetailView('request')
		} catch (reason) { setDraftError(reason instanceof Error ? reason.message : 'Test kaydedilemedi') }
		finally { setSaving('') }
	}
	const runDraft = () => {
		setDraftError('')
		try { execute(selected, checkInput(selected, draft)) }
		catch (reason) { setDraftError(reason instanceof Error ? reason.message : 'Taslak hazırlanamadı') }
	}
	const remove = async () => {
		setDraftError('')
		setSaving('delete')
		try {
			await api.deleteCheck(selected.id)
			const next = checks.find(check => check.id !== selected.id)
			setSelectedID(next?.id ?? '')
			if (checks.length === 1) onEmpty()
			await refresh()
		} catch (reason) { setDraftError(reason instanceof Error ? reason.message : 'Test silinemedi') }
		finally { setSaving(''); setDeleteConfirm(false) }
	}
	const linkedTarget = checkTargetText(selected, commands, httpRequests)
	const requestRows: [string, string][] = selected.kind === 'http' ? [
		...(selected.http_request_id ? [
			['İstek', linkedTarget],
			['Kaynak', 'Kayıtlı HTTP isteği, çalışırken okunur (değişkenler çözülür, betikler çalışmaz)'],
			['Hedef kapsamı', 'Çözülen URL’deki sunucu adından belirlenir'],
		] as [string, string][] : [
			['İstek', `${selected.http_method ?? 'GET'} ${selected.http_url ?? '—'}`],
			['Hedef kapsamı', selected.http_scope === 'remote' ? 'Uzak ortam' : 'Yerel / loopback'],
			['Başlıklar', Object.keys(selected.http_headers ?? {}).length ? JSON.stringify(selected.http_headers, null, 2) : 'Yok'],
			['Gövde', selected.http_body || 'Yok'],
		] as [string, string][]),
		['Beklenen durum', selected.expected_status?.length ? selected.expected_status.join(', ') : 'Herhangi bir 2xx'],
		['Gövdede aranan', selected.body_contains || 'Gövde beklentisi yok'],
		['Alan beklentileri', selected.assertions?.length ? selected.assertions.map(describeAssertion).join(' · ') : 'Yok'],
		['Zaman aşımı', `${selected.timeout_ms ?? 10000} ms`],
		['Tetikleyici', triggerLabel(selected.trigger)],
	] : [
		['Görev komutu', selectedCommand?.name ?? 'Görev komutu bulunamadı'],
		['Komut', selectedCommand?.command ?? '—'],
		['Klasör', selectedCommand?.cwd ?? '—'],
		['Zaman aşımı', `${selected.timeout_ms ?? 300000} ms`],
		['Tetikleyici', triggerLabel(selected.trigger)],
	]
	const methodBadge = 'min-w-[38px] rounded-md px-2 py-0.5 text-center font-mono text-[11px] font-extrabold'
	return <div className="flex flex-col gap-4" data-testid="checks-tests-panel">
		{!hideList && <><div className="flex items-start justify-between"><div><h3 className="mt-0 mb-1.5 text-[13px]">Testler</h3><p className="m-0 max-w-[380px] text-[12px] leading-[1.5] text-muted">Bir testi seçmek yalnız tanımını gösterir. İstek ya da görev yalnız Çalıştır'a basınca çalışır.</p></div>		<div className="flex items-center gap-[7px]"><span className="rounded-xl border border-purple-border bg-purple-soft px-2 py-1 text-[11px] whitespace-nowrap text-purple-text">{checks.length} bağlı</span><IconButton className="!size-7 [&_svg]:!size-[13px]" testId="toggle-all-checks" label={allCollapsed ? 'Tüm testleri genişlet' : 'Tüm testleri daralt'} pressed={!allCollapsed} onClick={toggleAll}>{allCollapsed ? <Plus /> : <Minus />}</IconButton></div></div>
		<TagFilter tags={collectTags(checks)} selected={selectedTags} onChange={setSelectedTags} testId="check-tag-filter" />
		{!listed.length ? <p className="mb-3 text-[11px] text-muted">Bu etiketlere uyan test yok.</p> : <div className="grid gap-[9px]">{listed.map(check => {
			const command = commands.find(item => item.id === check.command_id)
			const active = running(check.last_run?.status)
			const knownRuns = check.run_count ?? runs[check.id]?.length ?? (check.last_run ? 1 : 0)
			const closed = collapsed.has(check.id)
			return <article key={check.id} className={cn('flex cursor-pointer flex-col gap-0 overflow-hidden rounded-lg border border-line bg-surface p-0 transition-[border-color,background] duration-150 hover:border-line-strong focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue', selected.id === check.id && 'border-green-border bg-green-soft')} data-testid={`check-card-${check.id}`} tabIndex={0} onClick={() => selectCheck(check)} onKeyDown={event => { if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); selectCheck(check) } }}>
				<header className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-[3px] py-[5px] pr-1.5 pl-[5px]"><div className="grid w-full min-w-0 cursor-pointer grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2 border-0 bg-transparent p-[7px] text-left text-inherit hover:[&_strong]:text-blue-text max-[620px]:grid-cols-[auto_minmax(0,1fr)]" data-testid={`select-check-${check.id}`}><span className={cn(methodBadge, testKindTone(check.kind === 'http' ? checkMethod(check, httpRequests) : 'TASK'))}>{check.kind === 'http' ? checkMethod(check, httpRequests) : 'GÖREV'}</span><span className="flex min-w-0 items-center gap-2"><strong className="truncate text-[13px]">{check.name}</strong><Status value={check.last_run?.status ?? 'unknown'} /></span><span className="flex items-center gap-[5px] max-[620px]:hidden">{check.kind === 'http' && !check.http_request_id && <em className={cn('rounded-full border border-line-strong px-1.5 py-[3px] text-[11px] text-faint uppercase not-italic', check.http_scope === 'remote' && 'border-amber-border bg-amber-soft text-amber-text')}>{check.http_scope === 'remote' ? 'Uzak' : 'Yerel'}</em>}{check.trigger && check.trigger !== 'manual' && <em className="text-[11px] text-purple-text not-italic whitespace-nowrap">{check.trigger === 'before_start' ? 'başlamadan önce' : 'hazır olunca'}</em>}</span></div><span onClick={event => event.stopPropagation()}><IconButton testId={`toggle-check-${check.id}`} label={`${closed ? 'Genişlet' : 'Daralt'}: ${check.name}`} pressed={!closed} onClick={() => toggle(check.id)}>{closed ? <Plus /> : <Minus />}</IconButton></span></header>
				{!closed && <div className="check-card-body flex flex-col gap-[9px] border-t border-line px-3 pt-[11px] pb-3">{check.description && <p className="m-0 flex items-center gap-1 text-[12px] leading-[1.5] text-muted"><span className="min-w-0 truncate">{shortLine(check.description).line}</span>{shortLine(check.description).truncated && <InfoTip text={check.description} label={`${check.name} açıklaması`} />}</p>}<code className="block truncate font-mono text-[12px] leading-[1.45] text-secondary" title={check.kind === 'http' ? (check.http_request_id ? checkTargetText(check, commands, httpRequests) : check.http_url) : command?.command}>{check.kind === 'http' ? (check.http_request_id ? checkTargetText(check, commands, httpRequests) : check.http_url) : command ? `${command.name} · ${command.command}` : 'Görev komutu bulunamadı'}</code><footer className="flex items-center justify-between border-t border-line pt-[9px] max-[620px]:flex-col max-[620px]:items-stretch"><small className="text-[11px] text-faint">{knownRuns} çalıştırma{check.last_run?.started_at ? ` · son: ${new Date(check.last_run.started_at).toLocaleString('tr-TR')}` : ''}</small><div className="flex gap-1.5" onClick={event => event.stopPropagation()}>{knownRuns > 0 ? <button type="button" className={cn(button, buttonSmall, '!min-h-[30px]')} onClick={() => selectCheck(check, 'response')}><ScrollText /> Yanıt</button> : null}<button type="button" className={cn(button, buttonSmall, buttonPrimary, '!min-h-[30px]')} data-testid={`run-check-${check.id}`} onClick={() => execute(check)} disabled={busy === check.id || active || !accepting}><Play /> {busy === check.id || active ? 'Çalışıyor…' : 'Çalıştır'}</button></div></footer></div>}
			</article>
		})}</div>}
		</>}
		<section className="overflow-hidden rounded-xl border border-line" data-testid="check-detail-panel"><header className="check-detail-head flex min-h-[52px] items-center justify-between gap-3 border-b border-line-soft bg-raised px-3.5 py-2 max-[620px]:flex-col max-[620px]:items-stretch [&_strong]:truncate [&_strong]:text-[13px] [&_span]:text-[12px] [&_span]:text-muted"><div className="flex min-w-0 flex-col"><strong>{selected.name}</strong><span>{selected.kind === 'http' ? (selected.http_request_id ? `${checkMethod(selected, httpRequests)} · Bağlı istek` : `${selected.http_method ?? 'GET'} · ${selected.http_scope === 'remote' ? 'Uzak HTTP' : 'Yerel HTTP'}`) : 'Kayıtlı görev testi'}</span></div><div className="flex flex-wrap items-center gap-2 max-[620px]:justify-between"><button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid={`run-selected-check-${selected.id}`} onClick={() => execute(selected)} disabled={busy === selected.id || running(selected.last_run?.status) || !accepting}><Play /> {busy === selected.id || running(selected.last_run?.status) ? 'Çalışıyor…' : 'Çalıştır'}</button><div className={cn(segmented, 'check-detail-tabs h-9 max-[620px]:self-stretch')} role="tablist"><button type="button" role="tab" data-testid="check-request-tab" aria-selected={detailView === 'request'} className={cn(segmentItem, 'px-3 max-[620px]:flex-1', detailView === 'request' && segmentItemActive)} onClick={() => setDetailView('request')}>İstek</button><button type="button" role="tab" data-testid="check-response-tab" aria-selected={detailView === 'response'} className={cn(segmentItem, 'px-3 max-[620px]:flex-1', detailView === 'response' && segmentItemActive)} onClick={() => setDetailView('response')}>Yanıt</button><button type="button" role="tab" data-testid="check-edit-tab" aria-selected={detailView === 'edit'} className={cn(segmentItem, 'px-3 max-[620px]:flex-1', detailView === 'edit' && segmentItemActive)} onClick={() => { setDraftError(''); setDetailView('edit') }}>Düzenle</button></div></div></header>
			{detailView === 'request' ? <div className={checkRequest}><div className="flex items-center gap-1 text-[12px] text-muted" data-testid="check-readonly-note">Salt okunur tanım<InfoTip label="Bu görünüm hakkında" text="Tanıma bakmak istek göndermez, görev başlatmaz." /></div><Definition rows={requestRows} />{!!selected.tags?.length && <div className={chipsRow}>{selected.tags.map(tag => <button type="button" key={tag} onClick={() => setSelectedTags(current => toggleTag(current, tag))}>{tag}</button>)}</div>}</div> : detailView === 'response' ? <div className={checkResponse}>{error ? <div className={detailNote}><strong>Yanıt alınamadı</strong><span>{error}</span></div> : <RunLogPanel api={api} runs={history} runID={runID} setRunID={setRunID} testId="check-log-panel" emptyDetail="İsteği gözden geçir; yanıtı, beklentileri, stdout ve stderr çıktısını burada görmek için Çalıştır'a bas." />}</div> : <form className={checkEditor} data-testid="check-editor" onSubmit={event => event.preventDefault()}>
				<div className={checkEditorNote}><strong>Geçici taslak</strong><span>Buraya yazmak kayıtlı tanımı değiştirmez ve çalıştırmaz. Taslağı bir kez çalıştır, sıfırla ya da yeni test olarak kaydet.</span></div>
				<div className={formRow}><label>Ad<input value={draft.name} onChange={event => setDraft(current => ({ ...current, name: event.target.value }))} required /></label><label>Tür<select value={draft.kind} onChange={event => setDraft(current => ({ ...current, kind: event.target.value as CheckDraft['kind'], timeoutMS: event.target.value === 'http' ? '10000' : '300000' }))}><option value="http">HTTP isteği</option><option value="command">Kayıtlı görev</option></select></label></div>
				<label>Açıklama<textarea value={draft.description} onChange={event => setDraft(current => ({ ...current, description: event.target.value }))} rows={2} /></label>
				{draft.kind === 'http' ? <>{selected.http_request_id ? <div className={checkEditorNote} data-testid="check-linked-note"><strong>Bağlı istek</strong><span>{linkedTarget}. Test her çalıştığında yöntem, URL, başlıklar ve gövde kayıtlı HTTP isteğinden alınır.</span></div> : <><div className={checkHttpTarget}><label>Yöntem<select value={draft.method} onChange={event => setDraft(current => ({ ...current, method: event.target.value as CheckDraft['method'] }))}>{['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'].map(method => <option key={method}>{method}</option>)}</select></label><label>URL<input value={draft.url} onChange={event => setDraft(current => ({ ...current, url: event.target.value }))} placeholder="http://127.0.0.1:8080/health" required /></label><label>Kapsam<select value={draft.scope} onChange={event => setDraft(current => ({ ...current, scope: event.target.value as CheckDraft['scope'] }))}><option value="local">Yerel</option><option value="remote">Uzak</option></select></label></div><label>Başlıklar (JSON)<textarea value={draft.headers} onChange={event => setDraft(current => ({ ...current, headers: event.target.value }))} rows={3} spellCheck={false} /></label><label>İstek gövdesi<textarea value={draft.body} onChange={event => setDraft(current => ({ ...current, body: event.target.value }))} rows={4} spellCheck={false} /></label></>}<div className={formRow}><label>Beklenen durum<input value={draft.expectedStatus} onChange={event => setDraft(current => ({ ...current, expectedStatus: event.target.value }))} placeholder="200, 204" /></label><label>Gövdede aranan<input value={draft.bodyContains} onChange={event => setDraft(current => ({ ...current, bodyContains: event.target.value }))} /></label></div><div className="flex flex-col gap-1.5 text-[12px] text-muted"><span>JSON yanıtındaki alan beklentileri</span><AssertionRowsEditor testId="check-assertions" rows={draft.assertions} onChange={assertions => setDraft(current => ({ ...current, assertions }))} /></div></> : <label>Görev komutu<select value={draft.commandID} onChange={event => setDraft(current => ({ ...current, commandID: event.target.value }))} required><option value="">Kayıtlı bir görev seç…</option>{eligibleTasks.map(command => <option key={command.id} value={command.id}>{command.name} · {command.command}</option>)}</select></label>}
				<div className={formRow}><label>Zaman aşımı (ms)<input type="number" min="100" max={draft.kind === 'http' ? 120000 : 1800000} value={draft.timeoutMS} onChange={event => setDraft(current => ({ ...current, timeoutMS: event.target.value }))} required /></label><label>Tetikleyici<select value={draft.trigger} onChange={event => setDraft(current => ({ ...current, trigger: event.target.value as CheckDraft['trigger'] }))}><option value="manual">Elle</option>{selected.owner_type === 'stack' && <><option value="before_start">Başlamadan önce</option><option value="after_ready">Hazır olunca</option></>}</select></label></div><label>Etiketler<input value={draft.tags} onChange={event => setDraft(current => ({ ...current, tags: event.target.value }))} placeholder="smoke, api" /></label>
				{draftError && <p className={inlineError} role="alert">{draftError}</p>}{deleteConfirm && <div className={checkDeleteConfirm}><span>Bu kayıtlı test tanımı silinsin mi? Eski çalıştırmalar ve günlükler kalır.</span><button type="button" className={button} onClick={() => setDeleteConfirm(false)}>Vazgeç</button><button type="button" className={cn(button, buttonDanger)} data-testid="confirm-delete-check" onClick={remove} disabled={saving === 'delete'}><Trash2 /> {saving === 'delete' ? 'Siliniyor…' : 'Testi sil'}</button></div>}
				<footer><button type="button" className={cn(button, buttonDangerSubtle)} data-testid="delete-check" onClick={() => setDeleteConfirm(true)} disabled={!!saving}><Trash2 /> Sil</button><span /><button type="button" className={button} onClick={() => { setDraft(checkDraft(selected)); setDraftError('') }} disabled={!!saving}>Sıfırla</button><button type="button" className={cn(button, buttonPrimary)} data-testid="run-check-draft" onClick={runDraft} disabled={!!saving || busy === selected.id || !accepting || !draft.name.trim()}><Play /> {busy === selected.id ? 'Çalışıyor…' : 'Taslağı çalıştır'}</button><button type="button" className={button} data-testid="save-check-copy" onClick={saveCopy} disabled={!!saving || !draft.name.trim()}><Copy /> {saving === 'copy' ? 'Kaydediliyor…' : 'Yeni olarak kaydet'}</button></footer>
			</form>}
		</section>
	</div>
}

// Test kartındaki yöntem rozeti: GET yeşil, POST turuncu, TASK mor, diğerleri nötr.
const testKindTone = (label: string) => label === 'TASK' ? 'bg-purple-soft text-purple-text' : label === 'GET' ? 'bg-green-soft text-green-strong' : label === 'POST' ? 'bg-amber-soft text-amber-text' : 'bg-chip text-secondary'

function TestsPage({ data, query, busy, accepting, run, open, openOwner }: { data: Snapshot; query: string; busy: string; accepting: boolean; run: (check: CheckDefinition) => void; open: (check: CheckDefinition, view?: CheckDetailView) => void; openOwner: (check: CheckDefinition) => void }) {
	const [search, setSearch] = useState('')
	const [kind, setKind] = useState<CheckKindFilter>('all')
	const [owner, setOwner] = useState<CheckOwnerFilter>('all')
	const [selectedTags, setSelectedTags] = useState<string[]>([])
	const httpRequests = flattenHTTPRequests(data.http_collections)
	const catalog = { stacks: data.stacks, commands: data.commands, runs: [...data.runs, ...data.history.filter(run => !data.runs.some(item => item.id === run.id))], httpRequests }
	const tags = collectTags(data.checks)
	const visible = filterChecks(data.checks, { query: search.trim() || query, kind, owner, tags: selectedTags }, catalog)
	const kinds: [CheckKindFilter, string][] = [['all', 'Tüm türler'], ['http', 'HTTP'], ['command', 'Görev']]
	const owners: [CheckOwnerFilter, string][] = [['all', 'Tüm sahipler'], ['stack', 'Yığınlar'], ['command', 'Komutlar'], ['run', 'Çalıştırmalar']]
	const counts = visible.reduce((sum, check) => {
		const status = check.last_run?.status
		if (status === 'failed' || status === 'killed') sum.failed++
		else if (status === 'completed') sum.completed++
		else if (running(status)) sum.running++
		else sum.never++
		return sum
	}, { failed: 0, completed: 0, running: 0, never: 0 })
	const resultChip = 'flex h-10 items-center gap-2 rounded-lg border px-3.5 text-[13px] font-bold [&>strong]:text-[18px] [&>strong]:font-extrabold'
	const pill = 'rounded border border-line-soft bg-raised px-1.5 text-[11px] leading-5 text-muted'
	return <section className="flex flex-col gap-5" data-testid="tests-page">
		{!!data.checks.length && <section aria-label="Sonuçlar" className={cn(card, 'flex flex-wrap items-center gap-x-7 gap-y-3.5 px-5 py-4')}>
			<div className="flex min-w-0 flex-[1_1_360px] flex-col gap-2">
				<span className="text-[13px] leading-[18px] font-bold">Görünümde {visible.length} test</span>
				<div className="flex h-2.5 gap-[3px]" aria-hidden="true">{counts.failed > 0 && <span className="rounded-[5px] bg-red" style={{ flex: counts.failed }} />}{counts.completed > 0 && <span className="rounded-[5px] bg-accent" style={{ flex: counts.completed }} />}{counts.running > 0 && <span className="rounded-[5px] bg-amber" style={{ flex: counts.running }} />}{counts.never > 0 && <span className="rounded-[5px] bg-line" style={{ flex: counts.never }} />}</div>
			</div>
			<div className="flex flex-wrap gap-2">
				<div className={cn(resultChip, 'border-red-border bg-red-soft text-red-text')}><strong>{counts.failed}</strong>Hata veren</div>
				<div className={cn(resultChip, 'border-green-border bg-green-soft text-green-strong')}><strong>{counts.completed}</strong>Tamamlanan</div>
				{counts.running > 0 && <div className={cn(resultChip, 'border-amber-border bg-amber-soft text-amber-text')}><strong>{counts.running}</strong>Çalışan</div>}
				<div className={cn(resultChip, 'border-dashed border-line-strong bg-surface text-secondary')}><strong>{counts.never}</strong>Hiç çalışmayan</div>
			</div>
		</section>}
		<div className="flex flex-wrap items-center gap-2.5">
			<label className={cn(field, 'flex min-w-[240px] flex-[1_1_320px] items-center gap-2 text-muted focus-within:border-blue focus-within:shadow-[0_0_0_3px_var(--blue-soft)]')}><Search className="size-[18px] shrink-0" /><input className="h-full w-full min-w-0 border-0 bg-transparent text-[14px] text-strong outline-none placeholder:text-faint" data-testid="tests-search" aria-label="Testlerde ara" placeholder="Testlerde ara…" value={search} onChange={event => setSearch(event.target.value)} /></label>
			<div className={cn(segmented, 'max-w-full overflow-x-auto')} role="tablist" aria-label="Test türleri">{kinds.map(([id, label]) => <button key={id} type="button" data-testid={`tests-filter-kind-${id}`} role="tab" aria-selected={kind === id} className={cn(segmentItem, kind === id && segmentItemActive)} onClick={() => setKind(id)}>{label}</button>)}</div>
			<div className={cn(segmented, 'max-w-full overflow-x-auto')} role="tablist" aria-label="Test sahipleri">{owners.map(([id, label]) => <button key={id} type="button" data-testid={`tests-filter-owner-${id}`} role="tab" aria-selected={owner === id} className={cn(segmentItem, owner === id && segmentItemActive)} onClick={() => setOwner(id)}>{label}</button>)}</div>
			<TagFilter tags={tags} selected={selectedTags} onChange={setSelectedTags} testId="tests-tag-filter" />
		</div>
		{!data.checks.length ? <Empty title="Kayıtlı test yok" detail="Bir yığına, komuta ya da çalıştırmaya HTTP ya da görev testi ekle, burada görünür." /> : !visible.length ? <Empty title="Eşleşen test yok" detail="Aramayı temizle ya da başka bir tür, sahip veya etiket seç." /> : <div className="grid grid-cols-[repeat(auto-fill,minmax(min(340px,100%),1fr))] gap-4">{visible.map(check => {
			const ownerInfo = checkOwnerLabel(check, catalog)
			const target = checkTargetText(check, data.commands, httpRequests)
			const knownRuns = check.run_count ?? (check.last_run ? 1 : 0)
			const active = running(check.last_run?.status)
			const exists = checkOwnerExists(check, catalog)
			const label = check.kind === 'http' ? checkMethod(check, httpRequests) : 'TASK'
			const testLine = shortLine(check.description)
			return <article key={check.id} className={cn(card, 'flex min-w-0 cursor-pointer flex-col gap-3 p-4 transition-[border-color] duration-150 hover:border-line-strong focus-visible:border-line-strong', check.last_run?.status === 'failed' && 'border-red-border')} tabIndex={0} data-testid={`test-card-${check.id}`} onClick={() => open(check)} onKeyDown={event => { if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); open(check) } }}>
				<div className="flex min-w-0 flex-wrap items-center gap-2"><span className={cn('rounded-md px-2 font-mono text-[11px] leading-[22px] font-extrabold', testKindTone(label))}>{label === 'TASK' ? 'GÖREV' : label}</span><Status value={check.last_run?.status ?? 'unknown'} /></div>
				<h3 className="m-0 truncate text-[15px] leading-[22px] font-bold" title={check.name}>{check.name}</h3>
				{testLine.line && <p className="m-0 flex items-center gap-1 text-[13px] leading-[19px] text-secondary"><span className="min-w-0 truncate">{testLine.line}</span>{testLine.truncated && <InfoTip text={check.description} label={`${check.name} açıklaması`} testId={`test-info-${check.id}`} />}</p>}
				<code className="block truncate rounded-lg bg-raised px-2.5 py-1.5 font-mono text-[12px] leading-[1.45] text-ink" title={target}>{target}</code>
				<button type="button" className="block cursor-pointer self-start border-0 bg-transparent p-0 text-left text-[12px] font-semibold text-blue-text hover:text-strong disabled:cursor-default disabled:text-faint" data-testid={`open-test-owner-${check.id}`} disabled={!exists} onClick={event => { event.stopPropagation(); openOwner(check) }}>{ownerKindName(ownerInfo.kind)} · {ownerInfo.name}</button>
				<div className="flex min-h-[22px] flex-wrap gap-1">{check.kind === 'http' && !check.http_request_id && <span className={pill}>{check.http_scope === 'remote' ? 'Uzak' : 'Yerel'}</span>}{check.http_request_id && <span className={pill}>Bağlı istek</span>}{!!check.assertions?.length && <span className={pill}>{check.assertions.length} beklenti</span>}{check.trigger && check.trigger !== 'manual' && <span className={pill}>{check.trigger === 'before_start' ? 'başlamadan önce' : 'hazır olunca'}</span>}{check.tags?.map(tag => <button className={cn(pill, 'cursor-pointer font-[inherit] hover:border-green-border hover:bg-green-soft hover:text-green-strong')} type="button" key={tag} data-testid={`test-tag-${tag}`} onClick={event => { event.stopPropagation(); setSelectedTags(current => toggleTag(current, tag)) }}>{tag}</button>)}</div>
				<footer className="mt-auto flex flex-wrap items-center justify-between gap-2 border-t border-line-soft pt-3" onClick={event => event.stopPropagation()}><small className="text-[12px] text-faint">{knownRuns} çalıştırma{check.last_run?.started_at ? ` · son: ${new Date(check.last_run.started_at).toLocaleString('tr-TR')}` : ''}</small><div className="flex gap-1.5">{knownRuns > 0 ? <button type="button" className={cn(button, buttonSmall)} onClick={() => open(check, 'response')}><ScrollText /> Yanıt</button> : null}<button type="button" className={cn(button, buttonSmall, buttonPrimary)} data-testid={`run-test-${check.id}`} onClick={() => { open(check, 'response'); run(check) }} disabled={busy === check.id || active || !accepting}><Play /> {busy === check.id || active ? 'Çalışıyor…' : 'Çalıştır'}</button></div></footer>
			</article>
		})}</div>}
	</section>
}

function TestDrawer({ check, ownerLabel, commands, httpRequests, api, close, openOwner, runCheck, busy, accepting, refresh, initialView }: { check: CheckDefinition; ownerLabel: { kind: string; name: string }; commands: SavedCommand[]; httpRequests: HTTPRequest[]; api: AgentShellApi; close: () => void; openOwner: () => void; runCheck: (check: CheckDefinition, draft?: Partial<CheckInput>) => void; busy: string; accepting: boolean; refresh: () => Promise<void>; initialView: CheckDetailView }) {
	return <><button className={drawerScrim} aria-label="Test ayrıntılarını kapat" onClick={close} /><aside className={cn(drawerShell, 'w-[min(580px,96vw)]')} data-testid="test-detail-drawer" aria-label={`Test ayrıntıları: ${check.name}`}><header className={drawerHead}><div className="min-w-0 [&_h2]:m-0 [&_h2]:mb-2 [&_h2]:text-[15px]"><h2>{check.name}</h2><span className="flex items-center gap-[7px]"><Status value={check.last_run?.status ?? 'unknown'} /><em className={externalBadge}>{check.kind === 'http' ? 'HTTP' : 'Görev'}</em></span></div><div className="flex items-center gap-2 [&_svg]:size-[13px]"><button type="button" className={cn(button, buttonSmall, 'max-w-[220px] truncate')} data-testid="open-test-owner" title={`Aç: ${ownerKindName(ownerLabel.kind)}`} aria-label={`Aç: ${ownerKindName(ownerLabel.kind)} ${ownerLabel.name}`} onClick={openOwner}>{ownerLabel.name}</button><IconButton label="Test ayrıntılarını kapat" onClick={close}><X /></IconButton></div></header><div className={drawerBody}><ChecksPanel checks={[check]} commands={commands} httpRequests={httpRequests} api={api} run={runCheck} busy={busy} accepting={accepting} refresh={refresh} onEmpty={close} hideList initialView={initialView} /></div></aside></>
}

function CommandDrawer({ command, project, projects, workspaceID, collection, checks, commands, api, close, back, action, recreate, runCheck, remove, save, busy, globalBusy, accepting, refresh }: { command: SavedCommand; project?: Project; projects: Project[]; workspaceID: string | null; collection?: Collection; checks: CheckDefinition[]; commands: SavedCommand[]; api: AgentShellApi; close: () => void; back?: { label: string; action: () => void }; action: (a: 'start' | 'stop' | 'restart') => void; recreate: () => void; runCheck: (check: CheckDefinition, draft?: Partial<CheckInput>) => void; remove: () => void; save: (input: Partial<SavedCommand>) => void; busy: boolean; globalBusy: string; accepting: boolean; refresh: () => Promise<void> }) {
  const [tab, setTab] = useState<CommandDetailTab>('Overview')
  const [runs, setRuns] = useState<Run[]>(command.last_run ? [command.last_run] : [])
  const [source, setSource] = useState<{ available: boolean; path?: string; content?: string; truncated?: boolean; reason?: string }>({ available: false })
  const [runID, setRunID] = useState(command.active_run_id ?? command.last_run?.id ?? '')
  const [detailError, setDetailError] = useState('')
  const [lessons, setLessons] = useState<KnownError[]>()
  const [outputPreview, setOutputPreview] = useState<{ runID: string; content: string; state: 'loading' | 'ready' | 'empty' | 'error' }>({ runID: '', content: '', state: 'loading' })
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let cancelled = false
    let previewTimer: number | undefined
    setLoading(true)
    setLessons(undefined)
    setOutputPreview({ runID: '', content: '', state: 'loading' })
    Promise.all([api.getCommandRuns(command.id), api.getCommandSource(command.id)]).then(([history, script]) => {
      if (cancelled) return
      setRuns(history)
      setSource(script)
      const latest = mainRuns(history)[0]
      const latestRunID = latest?.id ?? ''
      setRunID(current => current || latestRunID)
      if (!latestRunID) {
        setOutputPreview({ runID: '', content: '', state: 'empty' })
        return
      }
      setOutputPreview({ runID: latestRunID, content: '', state: 'loading' })
      const loadPreview = () => api.getLogs(latestRunID, 'combined', 2).then(result => {
          if (cancelled) return
          const content = outputTail(result.content)
          setLessons(result.lessons)
          setOutputPreview({ runID: latestRunID, content, state: content ? 'ready' : 'empty' })
        }).catch(() => { if (!cancelled) setOutputPreview({ runID: latestRunID, content: '', state: 'error' }) })
      loadPreview()
      if (running(latest?.status)) previewTimer = window.setInterval(loadPreview, 1200)
    }).catch(error => { if (!cancelled) setDetailError(`Komut ayrıntıları yüklenemedi: ${error.message}`) }).finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true; if (previewTimer) window.clearInterval(previewTimer) }
  }, [api, command.id, command.active_run_id, command.last_run?.id, command.last_run?.status])
  const canStop = command.can_stop ?? running(command.status)
  const tabs: CommandDetailTab[] = [...(source.available ? ['Overview', 'Runs', 'Logs', 'Script'] as CommandDetailTab[] : ['Overview', 'Runs', 'Logs'] as CommandDetailTab[]), ...(checks.length ? ['Checks & Tests'] as CommandDetailTab[] : [])]
	const overviewRows: DefinitionRow[] = [[command.lifecycle_mode === 'external' ? 'Başlatma komutu' : 'Komut', command.command, { copy: true, testId: 'copy-command' }]]
	if (command.lifecycle_mode === 'external') overviewRows.push(['Durdurma komutu', command.stop_command ?? '—', { copy: true, testId: 'copy-stop-command' }], ['Yeniden başlatma komutu', command.restart_command || 'Durdur, sonra başlat', { copy: true, testId: 'copy-restart-command' }])
	if (command.lifecycle_mode === 'external') overviewRows.push(['Gözlenen durum', stateLabel(commandDisplayState(command))], ['Durum güveni', confidenceName(command.state_confidence ?? 'unknown')])
	if (command.driver === 'docker') overviewRows.push(...dockerOverviewRows(command))
	overviewRows.push(['Klasör', command.cwd], ['Proje', project?.name ?? 'Atanmamış'], ['Koleksiyon', collection?.name ?? 'Proje kökü'], ['Tür', kindName(command.kind)], ['Yaşam döngüsü', lifecycleName(command.lifecycle_mode ?? 'managed')], ['Kabuk', command.shell || '/bin/sh'], ['Eşzamanlılık', concurrencyName(command.concurrency_policy ?? 'forbid')], ['Önceki çalıştırmalar', String(command.run_count ?? runs.length)])
	return <><button className={drawerScrim} aria-label="Komut ayrıntılarını kapat" onClick={close} /><aside className={cn(drawerShell, 'w-[min(580px,96vw)]')} data-testid="command-detail-drawer" aria-label={`Komut ayrıntıları: ${command.name}`}><header className={drawerHead}><div className="min-w-0 [&_h2]:m-0 [&_h2]:mb-2 [&_h2]:text-[16px] [&_h2]:leading-[22px] [&_h2]:font-bold">{back && <button className="mb-[9px] flex max-w-[330px] cursor-pointer items-center gap-[5px] overflow-hidden border-0 bg-transparent p-0 text-[12px] text-ellipsis whitespace-nowrap text-blue-text hover:text-strong [&_svg]:size-[13px] [&_svg]:shrink-0" data-testid="drawer-back" onClick={back.action}><ArrowLeft /> Geri: {back.label}</button>}<h2>{command.name}</h2><span className="flex items-center gap-[7px]"><Status value={commandDisplayState(command)} className="font-semibold [&_i]:size-[7px]" />{command.lifecycle_mode === 'external' && <em className={externalBadge}>Harici</em>}{command.driver === 'docker' && <em className={externalBadge} data-testid="command-docker-badge">Docker</em>}</span></div><IconButton ghost className="!size-9" label="Komut ayrıntılarını kapat" onClick={close}><X /></IconButton></header><div className={tabBar} role="tablist">{tabs.map(name => <button data-testid={`command-tab-${name.toLowerCase()}`} role="tab" aria-selected={tab === name} className={cn(tabButton, tab === name && tabButtonActive)} onClick={() => setTab(name)} key={name}>{TAB_LABELS[name]}</button>)}</div><div className={drawerBody}>
	{tab === 'Overview' && <><VisibilityShortcuts ownerID={command.project_id} ownerName={project?.name} visibleIn={command.visible_in} workspaceID={workspaceID} projects={projects} testIdPrefix="command" onChange={visible_in => save({ visible_in })} busy={busy} />{!canStop && <LessonNotes lessons={lessons} />}<Definition rows={overviewRows.slice(0, 1)} /><dl className="m-0 -mt-1.5"><div className="mb-5 grid grid-cols-[105px_1fr]"><dt className="text-[12px] text-muted">Çıktı</dt><dd className="m-0 font-mono text-[12px] [overflow-wrap:anywhere]">{outputPreview.runID ? <OutputPreviewBlock content={outputPreview.content} state={outputPreview.state} testId="command-output-preview" onOpen={() => { setRunID(outputPreview.runID); setTab('Logs') }} /> : <span className="font-sans text-[12px] leading-[1.5] text-faint">{outputPreview.state === 'loading' ? 'Çalıştırma geçmişi yükleniyor…' : 'Önceki çalıştırma çıktısı yok.'}</span>}</dd></div></dl><Definition rows={overviewRows.slice(1)} />{!!command.parameters?.length && <><h3>Çalışma girdileri</h3><div className={parameterSchema}>{command.parameters.map(parameter => <div key={parameter.key}><span className={parameter.type === 'secret' ? 'text-green-strong' : ''}>{parameter.type === 'secret' ? '•••' : parameterTypeName(parameter.type)}</span><strong>{parameter.label}</strong><small>{parameter.required ? 'Zorunlu' : 'İsteğe bağlı'} · {parameter.binding === 'stdin' ? 'stdin' : 'geçici ' + parameter.env_var}</small>{parameter.description && <p>{parameter.description}</p>}</div>)}</div><p className={portNote}>Yalnız alan tanımları kaydedilir. Değerler her başlatma ve yeniden başlatmada yeniden istenir.</p></>}{detailError && <div className={detailNote}><strong>Ayrıntılar alınamadı</strong><span>{detailError}</span></div>}{command.driver === 'docker' && <DockerContainersSection command={command} />}{command.state_detail && <div className={detailNote}><strong>Yaşam döngüsü durumu</strong><span>{command.state_detail}</span></div>}{command.lifecycle_mode === 'external' && command.driver !== 'docker' && <ConvertDockerButton command={command} api={api} onApplied={refresh} />}{!!command.expected_ports?.length && <><h3>Beklenen portlar</h3><div className={chipsRow}>{command.expected_ports.map(port => <ExpectedPortChip key={port.port} port={port} verification={command.port_verifications?.find(item => item.port === port.port)} external={command.lifecycle_mode === 'external'} />)}</div>{command.lifecycle_mode === 'external' && <p className={portNote}>Dış denetim yalnız port geçişini gösterir, sürecin sahibini göstermez. Önceden açık portlar bu komuta atfedilmez.</p>}</>}{!!command.tags?.length && <><h3>Etiketler</h3><div className={chipsRow}>{command.tags.map(tag => <span className={chip} key={tag}>{tag}</span>)}</div></>}</>}
    {tab === 'Runs' && (loading ? <Empty title="Çalıştırmalar yükleniyor" detail="Komut geçmişi okunuyor." /> : runs.length ? <div className="overflow-hidden rounded-lg border border-line [&_button]:grid [&_button]:min-h-[62px] [&_button]:w-full [&_button]:cursor-pointer [&_button]:grid-cols-[minmax(0,1fr)_auto_18px] [&_button]:items-center [&_button]:gap-2.5 [&_button]:border-0 [&_button]:border-b [&_button]:border-line [&_button]:bg-raised [&_button]:px-3 [&_button]:py-2.5 [&_button]:text-left [&_button]:text-inherit [&_button:last-child]:border-b-0 [&_button:hover]:bg-hover [&_strong]:truncate [&_strong]:font-mono [&_strong]:text-[12px] [&_small]:text-[11px] [&_small]:text-faint [&_svg]:size-3.5 [&_svg]:text-muted">{runs.map(run => <button key={run.id} onClick={() => { setRunID(run.id); setTab('Logs') }}><div className="flex min-w-0 flex-col gap-[3px]"><strong>{run.lifecycle_action ? `${actionName(run.lifecycle_action)} · ` : ''}{run.command}</strong>{run.worktree && <span className="flex"><BranchBadge run={run} /></span>}<small>{run.started_at ? new Date(run.started_at).toLocaleString('tr-TR') : 'Başlamadı'} · {duration(run.started_at, run.ended_at)}</small></div><Status value={run.status} className="font-semibold [&_i]:size-[7px]" /><ScrollText /></button>)}</div> : <Empty title="Önceki çalıştırma yok" detail="Bu komut henüz AgentShell üzerinden başlatılmadı." />)}
    {tab === 'Logs' && <RunLogPanel api={api} runs={runs} runID={runID} setRunID={setRunID} testId="command-log-panel" />}
    {tab === 'Script' && <><div className="flex items-center justify-between rounded-t-md border border-b-0 border-line bg-raised px-3 py-2.5 [&_strong]:font-mono [&_strong]:text-[12px] [&_small]:text-[11px] [&_small]:text-faint"><div className="flex min-w-0 flex-col gap-0.5"><strong className="truncate">{source.path}</strong><small>Salt okunur · komutun çalışma klasöründen okundu</small></div><div className="flex items-center gap-2 [&_span]:text-[11px] [&_span]:text-faint">{source.truncated && <span>İlk 512 KiB</span>}<CopyButton text={source.content || ''} label="Betiği kopyala" testId="copy-script" compact /></div></div><pre className="m-0 min-h-[480px] overflow-auto rounded-b-md border border-line bg-terminal p-3.5 font-mono text-[12px] leading-5 whitespace-pre text-terminal-text [tab-size:2]" data-testid="command-script-panel">{source.content || '# Boş betik'}</pre></>}
	{tab === 'Checks & Tests' && <ChecksPanel checks={checks} commands={commands} api={api} run={runCheck} busy={globalBusy} accepting={accepting} refresh={refresh} onEmpty={() => setTab('Overview')} />}
	  </div><footer className={cn(drawerActions, 'grid [&>*]:flex-none', canStop && command.docker?.compose_services?.length ? 'grid-cols-[auto_1fr_auto_auto_auto]' : 'grid-cols-[auto_1fr_auto_auto]')}><button className={cn(button, buttonSmall, buttonDangerSubtle)} data-testid={`delete-command-${command.id}`} onClick={remove} disabled={busy || canStop} title={canStop ? 'Silmeden önce komutu durdur' : `Sil: ${command.name}`}><Trash2 /> Sil</button><span />{command.status === 'stopping' ? <button className={cn(button, buttonSmall, buttonDanger)} disabled><RefreshCw /> Durduruluyor…</button> : canStop ? <><button className={cn(button, buttonSmall, buttonDanger)} onClick={() => action('stop')} disabled={busy}><Square /> Durdur</button><button className={cn(button, buttonSmall)} onClick={() => action('restart')} disabled={busy || !accepting}><RotateCcw /> Yeniden başlat</button>{!!command.docker?.compose_services?.length && <button className={cn(button, buttonSmall)} data-testid="recreate-command" title="Yeniden oluştur (compose değişikliklerini uygula)" onClick={recreate} disabled={busy || !accepting}><RefreshCcwDot /> Yeniden oluştur</button>}</> : <button className={cn(button, buttonSmall, buttonPrimary)} onClick={() => action('start')} disabled={busy || !accepting}><Play /> {command.kind === 'task' ? 'Çalıştır' : 'Başlat'}</button>}</footer></aside></>
}

function StackDrawer({ stack, stacks, commands, project, projects, workspaceID, collection, checks, httpCollections, api, close, back, openGraph, openMember, openHTTP, action, memberAction, runCheck, save, remove, busy, globalBusy, accepting, refresh, initialEditing = false }: { stack: Stack; stacks: Stack[]; commands: SavedCommand[]; project?: Project; projects: Project[]; workspaceID: string | null; collection?: Collection; checks: CheckDefinition[]; httpCollections: HTTPCollection[]; api: AgentShellApi; close: () => void; back?: { label: string; action: () => void }; openGraph: () => void; openMember: (id: string) => void; openHTTP: () => void; action: (a: 'start' | 'stop' | 'restart', commandIDs?: string[], environment?: string) => void; memberAction: (command: SavedCommand, action: 'stop' | 'restart') => void; runCheck: (check: CheckDefinition, draft?: Partial<CheckInput>) => void; save: (input: Partial<Stack>) => void; remove: () => void; busy: boolean; globalBusy: string; accepting: boolean; refresh: () => Promise<void>; initialEditing?: boolean }) {
	const members = (stack.members ?? stack.commands ?? []).slice().sort((left, right) => (left.position ?? 0) - (right.position ?? 0))
	const normalized = () => members.map((member, position) => ({ ...member, position, depends_on: member.depends_on ?? [], wait_for: member.wait_for ?? 'spawn' as const, wait_timeout_ms: member.wait_timeout_ms ?? 30000 }))
	const isActive = (member: (typeof members)[number]) => member.can_stop ?? running(member.status)
	const [selectedIDs, setSelectedIDs] = useState<string[]>([])
	const [editing, setEditing] = useState(initialEditing)
	const [viewTab, setViewTab] = useState<StackDetailTab>('Overview')
	const [draft, setDraft] = useState(normalized)
	const [strategy, setStrategy] = useState<NonNullable<Stack['start_strategy']>>(stack.start_strategy ?? 'parallel')
	const [failurePolicy, setFailurePolicy] = useState<NonNullable<Stack['failure_policy']>>(stack.failure_policy ?? 'continue')
	const [prereqs, setPrereqs] = useState<StackPrerequisite[]>(stack.depends_on_stacks ?? [])
	const [memberRuns, setMemberRuns] = useState<Record<string, Run[]>>({})
	const [logMemberID, setLogMemberID] = useState('')
	const [logRunID, setLogRunID] = useState('')
	const [logsLoading, setLogsLoading] = useState(false)
	const [logsError, setLogsError] = useState('')
	const [library, setLibrary] = useState<EnvironmentLibrary>(emptyEnvironmentLibrary)
	const [openLogIDs, setOpenLogIDs] = useState<Set<string>>(() => new Set())
	const memberRunSignature = members.map(member => `${member.command_id}:${member.active_run_id ?? ''}:${member.status ?? ''}`).join('|')
	const serverEnv = stack.environment || 'local'
	const [draftEnv, setDraftEnv] = useState(serverEnv)
	const envNames = library.names.includes(draftEnv) ? library.names : [...library.names, draftEnv]
	useEffect(() => { setSelectedIDs([]); setEditing(initialEditing); setViewTab('Overview'); setDraft(normalized()); setStrategy(stack.start_strategy ?? 'parallel'); setFailurePolicy(stack.failure_policy ?? 'continue'); setPrereqs(stack.depends_on_stacks ?? []); setMemberRuns({}); setLogMemberID(''); setLogRunID(''); setOpenLogIDs(new Set()); setDraftEnv(stack.environment || 'local') }, [stack.id, initialEditing])
	useEffect(() => { setDraftEnv(serverEnv) }, [serverEnv])
	useEffect(() => { api.getEnvironments().then(setLibrary).catch(() => setLibrary(emptyEnvironmentLibrary)) }, [api, stack.id])
	useEffect(() => {
		if (viewTab !== 'Logs') return
		let cancelled = false
		setLogsLoading(true)
		setLogsError('')
		Promise.all(members.map(async member => [member.command_id, mainRuns(await api.getCommandRuns(member.command_id))] as const))
			.then(rows => {
				if (cancelled) return
				const next = Object.fromEntries(rows) as Record<string, Run[]>
				setMemberRuns(next)
				const preferred = members.find(member => isActive(member) && next[member.command_id]?.length)
					?? members.find(member => next[member.command_id]?.length)
					?? members[0]
				const preferredID = preferred?.command_id ?? ''
				setLogMemberID(current => current || preferredID)
				setLogRunID(current => current || (preferred?.active_run_id ?? next[preferredID]?.[0]?.id ?? ''))
			})
			.catch(error => { if (!cancelled) setLogsError(`Yığın çalıştırmaları yüklenemedi: ${error.message}`) })
			.finally(() => { if (!cancelled) setLogsLoading(false) })
		return () => { cancelled = true }
	}, [api, stack.id, viewTab, memberRunSignature])
	const available = members.filter(member => !isActive(member))
	const allSelected = available.length > 0 && available.every(member => selectedIDs.includes(member.command_id))
	const hasActive = members.some(isActive)
	const toggle = (id: string) => setSelectedIDs(current => current.includes(id) ? current.filter(value => value !== id) : [...current, id])
	const toggleAll = () => setSelectedIDs(allSelected ? [] : available.map(member => member.command_id))
	const toggleLog = (id: string) => setOpenLogIDs(current => {
		const next = new Set(current)
		if (next.has(id)) next.delete(id)
		else next.add(id)
		return next
	})
	const changeEnvironment = (name: string) => {
		if (name === draftEnv) return
		setDraftEnv(name)
		if (hasActive) {
			if (!window.confirm(`${stack.name} üyeleri ${name} ortamıyla yeniden başlayacak.`)) {
				setDraftEnv(serverEnv)
				return
			}
			action('restart', undefined, name)
		} else {
			save({ environment: name })
		}
	}
	const nameOf = (id: string) => members.find(member => member.command_id === id)?.name ?? commands.find(command => command.id === id)?.name ?? id
	const beginEdit = () => { setDraft(normalized()); setStrategy(stack.start_strategy ?? 'parallel'); setFailurePolicy(stack.failure_policy ?? 'continue'); setPrereqs(stack.depends_on_stacks ?? []); setEditing(true) }
	const updateMember = (id: string, patch: Partial<(typeof draft)[number]>) => setDraft(current => current.map(member => member.command_id === id ? { ...member, ...patch } : member))
	const moveMember = (index: number, direction: -1 | 1) => setDraft(current => {
		const target = index + direction
		if (target < 0 || target >= current.length) return current
		const next = current.slice()
		;[next[index], next[target]] = [next[target], next[index]]
		return next.map((member, position) => ({ ...member, position }))
	})
	const toggleDependency = (id: string, dependency: string) => setDraft(current => current.map(member => member.command_id !== id ? member : { ...member, depends_on: member.depends_on?.includes(dependency) ? member.depends_on.filter(value => value !== dependency) : [...(member.depends_on ?? []), dependency] }))
	const selectLogMember = (id: string) => {
		setLogMemberID(id)
		const member = members.find(item => item.command_id === id)
		setLogRunID(member?.active_run_id ?? memberRuns[id]?.[0]?.id ?? '')
	}
	const togglePrereq = (id: string) => setPrereqs(current => current.some(edge => edge.stack_id === id) ? current.filter(edge => edge.stack_id !== id) : [...current, { stack_id: id, wait_timeout_ms: 90000 }])
	const updatePrereqTimeout = (id: string, wait_timeout_ms: number) => setPrereqs(current => current.map(edge => edge.stack_id === id ? { ...edge, wait_timeout_ms } : edge))
	const blockedPrereqIDs = (() => {
		const blocked = new Set<string>([stack.id])
		const walk = (id: string) => {
			stacks.forEach(candidate => {
				if (!blocked.has(candidate.id) && candidate.depends_on_stacks?.some(edge => edge.stack_id === id)) {
					blocked.add(candidate.id)
					walk(candidate.id)
				}
			})
		}
		walk(stack.id)
		return blocked
	})()
	const prereqOptions = stacks.filter(candidate => !blockedPrereqIDs.has(candidate.id))
	const prereqName = (id: string) => stacks.find(candidate => candidate.id === id)?.name ?? id
	const graph = buildStackGraph(
		members.map(member => { const command = commands.find(item => item.id === member.command_id) ?? member.command; return { id: member.command_id, name: nameOf(member.command_id), state: memberDisplayState(member, command), external: (member.lifecycle_mode ?? command?.lifecycle_mode) === 'external', docker: command?.driver === 'docker', depends_on: member.depends_on, wait_for: member.wait_for, wait_timeout_ms: member.wait_timeout_ms } }),
		(stack.depends_on_stacks ?? []).map(edge => { const other = stacks.find(candidate => candidate.id === edge.stack_id); return { id: edge.stack_id, name: prereqName(edge.stack_id), wait_timeout_ms: edge.wait_timeout_ms, running: other?.running_count, total: other?.total_count } }),
	)
	const saveOrchestration = () => {
		save({ start_strategy: strategy, failure_policy: failurePolicy, members: draft.map(({ command_id, position, depends_on, wait_for, wait_timeout_ms, environment, env }) => ({ command_id, position, depends_on, wait_for, wait_timeout_ms, environment, env })), depends_on_stacks: prereqs })
		setEditing(false)
	}
	const tabs: StackDetailTab[] = ['Overview', 'Logs', 'HTTP', ...(checks.length ? ['Checks & Tests'] as StackDetailTab[] : [])]
	return <><button className={drawerScrim} aria-label="Yığın ayrıntılarını kapat" onClick={close} /><aside className={cn(drawerShell, 'w-[min(640px,96vw)]')} data-testid="stack-detail-drawer" aria-label={`Yığın ayrıntıları: ${stack.name}`}><header className={cn(drawerHead, 'min-h-0 flex-col items-stretch gap-2.5 pb-3')}><div className="flex items-start justify-between gap-3"><div className="min-w-0 [&_h2]:m-0 [&_h2]:mb-2 [&_h2]:text-[15px]">{back && <button className="mb-[9px] flex max-w-[330px] cursor-pointer items-center gap-[5px] overflow-hidden border-0 bg-transparent p-0 text-[12px] text-ellipsis whitespace-nowrap text-blue-text hover:text-strong [&_svg]:size-[13px] [&_svg]:shrink-0" data-testid="drawer-back" onClick={back.action}><ArrowLeft /> Geri: {back.label}</button>}<h2>{stack.name}</h2><Status value={stack.status} /></div><div className="flex items-center gap-2 [&_svg]:size-[13px]">{!editing && <button type="button" className={cn(button, buttonSmall)} data-testid={`stack-drawer-graph-${stack.id}`} onClick={openGraph}><Network /> Graf</button>}{editing ? <button className={cn(button, buttonSmall)} onClick={() => setEditing(false)} disabled={busy}>Düzenlemeyi bırak</button> : <button className={cn(button, buttonSmall)} data-testid={`edit-stack-orchestration-${stack.id}`} onClick={beginEdit} disabled={busy || hasActive} title={hasActive ? 'Orkestrasyonu düzenlemeden önce bütün üyeleri durdur' : 'Bağımlılık orkestrasyonunu düzenle'}><Settings /> Orkestrasyon</button>}<IconButton label="Yığın ayrıntılarını kapat" onClick={close}><X /></IconButton></div></div><div className={cn(stackEnvBar, envEdge(envTone(draftEnv)))}><EnvPicker compact label="Ortam" names={envNames} value={draftEnv} testId={`stack-environment-${stack.id}`} ariaLabel="Yığın ortamı" onChange={changeEnvironment} /></div></header>{!editing && <div className={tabBar} role="tablist">{tabs.map(name => <button data-testid={`stack-tab-${name.toLowerCase()}`} role="tab" aria-selected={viewTab === name} className={cn(tabButton, viewTab === name && tabButtonActive)} onClick={() => setViewTab(name)} key={name}>{TAB_LABELS[name]}</button>)}</div>}<div className={drawerBody}>
		{stack.description && <p className="mb-[22px] flex items-start gap-1 text-[12px] leading-[1.6] text-secondary" data-testid="stack-drawer-description"><span className="min-w-0 flex-1 truncate">{shortLine(stack.description, 140).line}</span>{shortLine(stack.description, 140).truncated && <InfoTip text={stack.description} label="Notun tamamı" testId="stack-drawer-note" align="right" />}</p>}
		{!editing && viewTab === 'Overview' && <VisibilityShortcuts ownerID={stack.project_id} ownerName={project?.name} visibleIn={stack.visible_in} workspaceID={workspaceID} projects={projects} testIdPrefix="stack" onChange={visible_in => save({ visible_in })} busy={busy} />}
		{editing ? <div className="flex flex-col gap-3.5" data-testid="stack-orchestration-editor">
			<div className={orchestrationIntro}><strong>Bağımlılık orkestrasyonu</strong><span>Satırlar, bağımlılıkları ayarlanan koşulu sağlayınca başlar. Durdurma, bağımlılık sırasının tersine işler.</span></div>
			<div className={orchestrationOptions}><label>Başlatma stratejisi<select aria-label="Yığın başlatma stratejisi" value={strategy} onChange={event => setStrategy(event.target.value as typeof strategy)}><option value="parallel">Paralel, bağımlılık dalgaları</option><option value="sequential">Sıralı, birer birer</option></select></label><label>Hata olunca<select aria-label="Yığın hata politikası" value={failurePolicy} onChange={event => setFailurePolicy(event.target.value as typeof failurePolicy)}><option value="stop">Bağımlıları başlatma</option><option value="continue">Bağımsız kollara devam et</option></select></label></div>
			<fieldset className={stackPrereqs} data-testid="stack-prerequisites-editor"><legend>Önkoşul yığınlar</legend><span>Bu yığının üyeleri başlamadan önce bu yığınlar yeterince ayakta olmalı. Bu yığını durdurmak onları durdurmaz.</span><div className={dependencyOptions}>{prereqOptions.map(candidate => <label key={candidate.id}><input type="checkbox" data-testid={`stack-prereq-${candidate.id}`} checked={prereqs.some(edge => edge.stack_id === candidate.id)} onChange={() => togglePrereq(candidate.id)} /><span>{candidate.name}</span></label>)}{prereqOptions.length === 0 && <small>Başka yığın yok.</small>}</div>{prereqs.map(edge => <label key={edge.stack_id} className={prereqTimeout}>{prereqName(edge.stack_id)} için zaman aşımı (ms)<input aria-label={`${prereqName(edge.stack_id)} önkoşul zaman aşımı`} type="number" min="100" max="600000" step="100" value={edge.wait_timeout_ms ?? 90000} onChange={event => updatePrereqTimeout(edge.stack_id, Number(event.target.value))} /></label>)}</fieldset>
			<div className="flex flex-col gap-2.5">{draft.map((member, index) => {
				const command = commands.find(item => item.id === member.command_id) ?? member.command
				return <article className={orchestrationMember} data-testid={`stack-member-config-${member.command_id}`} key={member.command_id}><header><span className={memberPosition}>{index + 1}</span><div><strong>{member.name ?? command?.name ?? member.command_id}</strong><code>{command?.command ?? member.command_id}</code></div><div><IconButton label={`Yukarı taşı: ${nameOf(member.command_id)}`} onClick={() => moveMember(index, -1)} disabled={index === 0 || busy}><ChevronUp /></IconButton><IconButton label={`Aşağı taşı: ${nameOf(member.command_id)}`} onClick={() => moveMember(index, 1)} disabled={index === draft.length - 1 || busy}><ChevronDown /></IconButton></div></header><div className={memberCondition}><label>Şu olunca tamam say<select aria-label={`${nameOf(member.command_id)} bekleme koşulu`} value={member.wait_for} onChange={event => updateMember(member.command_id, { wait_for: event.target.value as 'spawn' | 'ready' | 'exit' })}><option value="spawn">Süreç başlatıldı</option><option value="ready">Beklenen portlar hazır</option><option value="exit">Komut başarıyla bitti</option></select></label><label>Zaman aşımı (ms)<input aria-label={`${nameOf(member.command_id)} bekleme zaman aşımı`} type="number" min="100" max="600000" step="100" value={member.wait_timeout_ms} onChange={event => updateMember(member.command_id, { wait_timeout_ms: Number(event.target.value) })} /></label></div><EnvPicker compact label="Ortam sabitle" names={library.names} value={member.environment ?? ''} emptyLabel="Yığınla aynı" testId={`stack-member-env-${member.command_id}`} ariaLabel={`${nameOf(member.command_id)} ortamı`} onChange={name => updateMember(member.command_id, { environment: name })} /><fieldset><legend>Şunlardan sonra başlar</legend><div className={dependencyOptions}>{draft.filter(candidate => candidate.command_id !== member.command_id).map(candidate => <label key={candidate.command_id}><input type="checkbox" checked={member.depends_on?.includes(candidate.command_id) ?? false} onChange={() => toggleDependency(member.command_id, candidate.command_id)} /><span>{nameOf(candidate.command_id)}</span></label>)}{draft.length === 1 && <small>Yığında başka üye yok.</small>}</div></fieldset></article>
			})}</div>
			<div className="flex justify-end [&_svg]:size-3.5"><button className={cn(button, buttonPrimary)} data-testid={`save-stack-orchestration-${stack.id}`} onClick={saveOrchestration} disabled={busy}><Save /> Orkestrasyonu kaydet</button></div>
		</div> : viewTab === 'HTTP' ? <StackHTTPPanel collections={httpCollections} stack={stack} library={library} environment={draftEnv} api={api} accepting={accepting} refresh={refresh} openHTTP={openHTTP} /> : viewTab === 'Checks & Tests' ? <ChecksPanel checks={checks} commands={commands} api={api} run={runCheck} busy={globalBusy} accepting={accepting} refresh={refresh} onEmpty={() => setViewTab('Overview')} /> : viewTab === 'Logs' ? <div className="min-w-0" data-testid="stack-log-view">
			<div className={stackLogHeading}><div><h3>Üye günlükleri</h3><small>Bir üye seç, güncel ya da önceki çalıştırma çıktısını incele.</small></div>{logsLoading && <span><RefreshCw /> Çalıştırmalar yükleniyor…</span>}</div>
			<div className={stackLogMembers} role="tablist" aria-label="Yığın üyeleri">{members.map(member => { const command = commands.find(item => item.id === member.command_id) ?? member.command; return <button key={member.command_id} role="tab" data-testid={`stack-log-member-${member.command_id}`} aria-selected={logMemberID === member.command_id} className={cn(stackLogMember, logMemberID === member.command_id && stackLogMemberOn)} onClick={() => selectLogMember(member.command_id)}><span><strong>{nameOf(member.command_id)}</strong><small>{memberRuns[member.command_id]?.length ?? 0} çalıştırma{(member.lifecycle_mode ?? command?.lifecycle_mode) === 'external' ? ' · harici' : ''}</small></span><Status value={memberDisplayState(member, command)} /></button> })}</div>
			{logsError ? <div className={detailNote}><strong>Günlükler alınamadı</strong><span>{logsError}</span></div> : logMemberID && !logsLoading ? <RunLogPanel api={api} runs={memberRuns[logMemberID] ?? []} runID={logRunID} setRunID={setLogRunID} testId="stack-log-panel" /> : <Empty title="Üye çalıştırmaları yükleniyor" detail="Çalıştırma geçmişi ve birleşik çıktı okunuyor." />}
		</div> : <>
			<div className="mt-1 flex flex-wrap items-center gap-x-5 gap-y-1.5 text-[12px] leading-[18px] text-muted" aria-hidden="true"><strong className="text-[13px] text-strong">Başlatma sırası</strong>{(stack.depends_on_stacks ?? []).length > 0 && <span className="flex items-center gap-1.5"><i className="w-[22px] border-t-2 border-dashed border-purple" />Önkoşul yığın</span>}<span className="flex items-center gap-1.5"><i className="w-[22px] border-t-2 border-line-strong" />Hazır olunca başlar</span></div>
			{graph.warnings.map(warning => <div key={warning} role="status" data-testid="stack-graph-warning" className="mt-2 rounded-lg border border-amber-border bg-amber-soft px-3 py-2 text-[12px] text-amber-text">{warning}</div>)}
			<GraphCanvas className="mt-2" testId="stack-graph" ariaLabel="Yığın başlatma sırası grafı" nodes={graph.nodes.map(node => node.id.startsWith('stack:') ? node : { ...node, onSelect: () => openMember(node.id) })} edges={graph.edges} layerLabels={graph.layerLabels} options={{ nodeWidth: 172, nodeHeight: 58, gapMain: 56, gapCross: 14, padding: 28 }} />
			<section className={cn(envContext, envEdge(envTone(draftEnv)))}>
				<StackExtrasEditor stack={stack} envName={draftEnv} save={save} busy={busy} />
			</section>
			<Definition rows={[["Proje", project?.name ?? "Atanmamış"], ["Koleksiyon", collection?.name ?? "Proje kökü"], ["Başlatma", strategyName(stack.start_strategy ?? "parallel")], ["Hata politikası", failureName(stack.failure_policy ?? "continue")], ["Üyeler", `${stack.running_count ?? members.filter(isActive).length}/${stack.total_count ?? members.length} çalışıyor`]]} />
				{(stack.depends_on_stacks ?? []).length > 0 && <div className="sr-only" aria-label="Önkoşul yığınlar">{(stack.depends_on_stacks ?? []).map(edge => <div key={edge.stack_id} data-testid={`stack-prereq-summary-${edge.stack_id}`}><span>önkoşul</span><strong>{prereqName(edge.stack_id)}</strong><small>{Math.round((edge.wait_timeout_ms ?? 90000) / 1000)} sn</small></div>)}</div>}
			<div className="sr-only" aria-label="Yığın bağımlılık sırası" data-testid="stack-flow-list">{members.map((member, index) => { const command = commands.find(item => item.id === member.command_id) ?? member.command; return <div key={member.command_id}><span>{index + 1}</span><strong>{nameOf(member.command_id)}</strong><small>{member.depends_on?.length ? `${member.depends_on.map(nameOf).join(', ')} sonrası` : 'kök'} · bekleme: {waitName(member.wait_for ?? 'spawn')} · {member.wait_timeout_ms ?? 30000} ms · {stateText(memberDisplayState(member, command))}{(member.lifecycle_mode ?? command?.lifecycle_mode) === 'external' ? ' harici' : ''}</small></div> })}</div>
			<div className={stackMemberHeading}><div><h3>Başlatılacak üyeleri seç</h3><small>Bağımlılıklar kendiliğinden eklenir; çalışan üyelere dokunulmaz.</small></div><button className={textButton} onClick={toggleAll} disabled={!available.length}>{allSelected ? "Temizle" : "Boştakileri seç"}</button></div>
			<div className={stackMemberPicker}>{members.map(member => {
				const command = commands.find(item => item.id === member.command_id) ?? member.command
				const active = isActive(member)
				const external = (member.lifecycle_mode ?? command?.lifecycle_mode) === 'external'
				const currentState = memberDisplayState(member, command)
				const logOpen = openLogIDs.has(member.command_id)
				const memberName = member.name ?? command?.name ?? member.command_id
				return <div className={stackMemberBlock} key={member.command_id}>
					<div className={stackMemberRow} data-testid={`stack-member-${member.command_id}`} aria-expanded={logOpen} onClick={() => toggleLog(member.command_id)}>
						<div className={stackMemberSelect}>
							<label title={active ? `${memberName} zaten başlatıldı` : `Seç: ${memberName}`} onClick={event => event.stopPropagation()}>
								<input type="checkbox" aria-label={`Seç: ${memberName}`} checked={selectedIDs.includes(member.command_id)} disabled={active || busy} onChange={() => toggle(member.command_id)} />
							</label>
							<span>
								<strong>{memberName}</strong>
								<code>{command?.command ?? member.command_id}</code>
								<small>{command?.cwd ?? 'Kayıtlı yığın üyesi'}</small>
							</span>
							<span className={stackMemberToggle} aria-hidden="true">{logOpen ? <ChevronUp /> : <ChevronDown />}</span>
						</div>
						<div className={stackMemberState}>
							<span><Status value={currentState} />{external && <em className={externalBadge}>Harici</em>}{command?.driver === 'docker' && <em className={externalBadge}>Docker</em>}</span>
							{member.state_detail && <small title={member.state_detail}>{member.state_detail}</small>}{command?.driver === 'docker' && command.docker_note && <small title={command.docker_note}>{command.docker_note}</small>}
							<div className={stackMemberActions} onClick={event => event.stopPropagation()}>
								{active && command && <button className={cn(button, buttonSmall, buttonDanger)} data-testid={`stack-member-stop-${member.command_id}`} onClick={() => memberAction(command, 'stop')} disabled={globalBusy === member.command_id}><Square /> Durdur</button>}
								<button className={cn(button, buttonSmall)} data-testid={`stack-member-logs-${member.command_id}`} aria-pressed={logOpen} onClick={() => toggleLog(member.command_id)}><ScrollText /> Günlükler</button>
								<button className={cn(button, buttonSmall)} data-testid={`stack-member-details-${member.command_id}`} onClick={() => openMember(member.command_id)}><ChevronRight /> Ayrıntılar</button>
							</div>
						</div>
					</div>
					{logOpen && <MemberLogCard api={api} commandID={member.command_id} runID={member.active_run_id} live={active} onOpen={() => { setLogMemberID(member.command_id); setLogRunID(member.active_run_id ?? ''); setViewTab('Logs') }} onClose={() => toggleLog(member.command_id)} testId={`stack-member-log-${member.command_id}`} />}
				</div>
			})}</div>
		</>}
	</div>{!editing && <footer className={cn(drawerActions, 'flex-wrap [&>*]:flex-none')}><button className={cn(button, buttonDangerSubtle)} data-testid={`drawer-delete-stack-${stack.id}`} onClick={remove} disabled={busy || hasActive}><Trash2 /> Sil</button>{hasActive && <><button className={cn(button, buttonDanger)} onClick={() => action("stop")} disabled={busy}><Square /> Tümünü durdur</button><button className={button} onClick={() => action("restart")} disabled={busy || !accepting}><RotateCcw /> Tümünü yeniden başlat</button></>}<button className={cn(button, buttonPrimary, 'ml-auto')} data-testid={`start-selected-stack-${stack.id}`} onClick={() => { action("start", selectedIDs); setSelectedIDs([]) }} disabled={busy || !accepting || selectedIDs.length === 0}><Play /> Seçilenleri başlat ({selectedIDs.length})</button></footer>}</aside></>
}

function StackExtrasEditor({ stack, envName, save, busy }: { stack: Stack; envName: string; save: (input: Partial<Stack>) => void; busy: boolean }) {
	const extras = stack.env ?? {}
	const keys = Object.keys(extras)
	const [draft, setDraft] = useState('')
	const setCell = (key: string, value: string, keepEmpty = false) => {
		const row = { ...(extras[key] ?? {}) }
		if (value === '' && !keepEmpty) delete row[envName]
		else row[envName] = value
		const next = { ...extras }
		if (Object.keys(row).length) next[key] = row
		else delete next[key]
		save({ env: next })
	}
	return <fieldset className={cn(stackExtras, envEdge(envTone(envName)))} data-testid="stack-extras-editor"><legend>{envName} için yığın ekleri</legend><span>Anahtarları yalnız bu yığın için değiştir. Ortam profili üstte seçilir.</span>{keys.map(key => <label className={stackExtraRow} key={`${key}:${envName}`}><code>{key}</code><input aria-label={`${key} ${envName} eki`} defaultValue={extras[key]?.[envName] ?? ''} onBlur={event => setCell(key, event.target.value)} disabled={busy} /></label>)}<div className={stackExtrasAdd}><input data-testid="stack-extra-key" value={draft} onChange={event => setDraft(event.target.value)} placeholder="FEATURE_FLAG" onKeyDown={event => { if (event.key === 'Enter' && draft.trim()) { const key = draft.trim(); setDraft(''); setCell(key, extras[key]?.[envName] ?? '', true) } }} /><button className={cn(button, buttonSmall)} data-testid="stack-extra-add" disabled={busy || !draft.trim()} onClick={() => { const key = draft.trim(); setDraft(''); setCell(key, extras[key]?.[envName] ?? '', true) }}>Anahtar ekle</button></div></fieldset>
}

export function DetailDrawer({ run, tab, setTab, close, back, checks, commands, api, action, runCheck, busy, globalBusy, accepting, refresh }: { run: Run; tab: DetailTab; setTab: (t: DetailTab) => void; close: () => void; back?: { label: string; action: () => void }; checks: CheckDefinition[]; commands: SavedCommand[]; api: AgentShellApi; action: (a: 'stop' | 'restart') => void; runCheck: (check: CheckDefinition, draft?: Partial<CheckInput>) => void; busy: boolean; globalBusy: string; accepting: boolean; refresh: () => Promise<void> }) {
  const listeners = run.listeners ?? []
  const tabs: DetailTab[] = ['Overview', 'Logs', 'Processes', 'Ports', 'Details', ...(checks.length ? ['Checks & Tests'] as DetailTab[] : [])]
	const initialPreview = outputTail(run.output_preview ?? '')
	const [outputPreview, setOutputPreview] = useState<{ content: string; state: 'loading' | 'ready' | 'empty' | 'error' }>({ content: initialPreview, state: initialPreview ? 'ready' : 'loading' })
	const [lessons, setLessons] = useState<KnownError[]>()
	useEffect(() => { setLessons(undefined) }, [run.id])
	useEffect(() => {
		let cancelled = false
		let timer: number | undefined
		const fallback = outputTail(run.output_preview ?? '')
		setOutputPreview({ content: fallback, state: fallback ? 'ready' : 'loading' })
		const load = () => api.getLogs(run.id, 'combined', 2).then(result => {
			if (cancelled) return
			const content = outputTail(result.content)
			setLessons(result.lessons)
			setOutputPreview({ content, state: content ? 'ready' : 'empty' })
		}).catch(() => { if (!cancelled) setOutputPreview(current => current.content ? current : { content: '', state: 'error' }) })
		load()
		if (running(run.status)) timer = window.setInterval(load, 1200)
		return () => { cancelled = true; if (timer) window.clearInterval(timer) }
	}, [api, run.id, run.output_preview, run.status])
  return <><button className={drawerScrim} aria-label="Çalıştırma ayrıntılarını kapat" onClick={close} /><aside className={drawerShell} data-testid="run-detail-drawer" aria-label={`${run.label} ayrıntıları`}><header className={drawerHead}><div className="min-w-0 [&_h2]:m-0 [&_h2]:mb-2 [&_h2]:text-[16px] [&_h2]:leading-[22px] [&_h2]:font-bold">{back && <button className="mb-[9px] flex max-w-[330px] cursor-pointer items-center gap-[5px] overflow-hidden border-0 bg-transparent p-0 text-[12px] text-ellipsis whitespace-nowrap text-blue-text hover:text-strong [&_svg]:size-[13px] [&_svg]:shrink-0" data-testid="drawer-back" onClick={back.action}><ArrowLeft /> Geri: {back.label}</button>}<h2>{run.label}</h2><Status value={run.status} className="font-semibold [&_i]:size-[7px]" /></div><IconButton ghost className="!size-9" label="Çalıştırma ayrıntılarını kapat" onClick={close}><X /></IconButton></header><div className={tabBar} role="tablist">{tabs.map(name => <button data-testid={`detail-tab-${name.toLowerCase()}`} role="tab" aria-selected={tab === name} className={cn(tabButton, tab === name && tabButtonActive)} onClick={() => setTab(name)} key={name}>{TAB_LABELS[name]}</button>)}</div><div className={drawerBody}>
    {tab === 'Overview' && <><LessonNotes lessons={lessons} /><Definition rows={[['Komut', run.command, { copy: true, testId: 'copy-run-command' }]]} /><dl className="m-0 -mt-1.5"><div className="mb-5 grid grid-cols-[105px_1fr]"><dt className="text-[12px] text-muted">Çıktı</dt><dd className="m-0 font-mono text-[12px] [overflow-wrap:anywhere]"><OutputPreviewBlock content={outputPreview.content} state={outputPreview.state} testId="run-output-preview" onOpen={() => setTab('Logs')} /></dd></div></dl><Definition rows={[...(run.worktree ? [['Worktree', `${run.worktree.branch} · ${run.worktree.path}`] as DefinitionRow] : []), ...(run.worktree && run.stop_reason && run.stop_reason !== 'requested' ? [['Durma sebebi', run.stop_reason] as DefinitionRow] : []), ['Klasör', run.cwd], ['Başlangıç', run.started_at ? new Date(run.started_at).toLocaleString('tr-TR') : '—'], ['Kaynak', sourceName(run.source ?? 'User')], ['Kabuk', run.shell ?? 'varsayılan'], ['Çıkış kodu', run.exit_code?.toString() ?? '—']]} /><h3>Portlar ({listeners.length})</h3><div className="overflow-hidden rounded-lg border border-line [&>div]:grid [&>div]:min-h-[42px] [&>div]:grid-cols-[52px_1fr_80px_auto] [&>div]:items-center [&>div]:gap-2.5 [&>div]:border-b [&>div]:border-line-soft [&>div]:px-[9px] [&>div]:py-1 [&>div]:text-[12px] [&>div:last-child]:border-0 max-[620px]:[&>div]:grid-cols-[42px_1fr_auto] max-[620px]:[&_.inline-flex]:hidden">{listeners.map(p => <div key={p.port}><strong className="text-[13px]">{p.port}</strong><span className="text-secondary">{p.name ?? p.protocol}</span><Status value={p.status ?? 'listening'} className="font-semibold [&_i]:size-[7px]" /><PortAction port={p} className="min-h-7" /></div>)}</div><h3>Kaynak kullanımı</h3><Metric label="CPU" value={`${run.cpu_percent?.toFixed(1) ?? 0}%`} percent={run.cpu_percent ?? 0} /><Metric label="Bellek" value={humanBytes(run.memory_bytes)} percent={Math.min(100, (run.memory_bytes ?? 0) / 5_000_000)} /></>}
    {tab === 'Logs' && <RunLogPanel api={api} runs={[run]} runID={run.id} setRunID={() => undefined} testId="log-panel" hideRunSelect />}
    {tab === 'Processes' && <div className="[&>div]:grid [&>div]:grid-cols-[65px_1fr_auto_auto] [&>div]:items-center [&>div]:gap-2 [&>div]:border-b [&>div]:border-line-soft [&>div]:px-1 [&>div]:py-[13px] [&>div]:text-[12px] [&_code]:truncate [&_code]:font-mono [&_code]:text-strong">{run.processes?.map(p => <div key={p.pid}><strong>PID {p.pid}</strong><code>{p.command ?? run.command}</code><span>{p.cpu_percent?.toFixed(1) ?? 0}% CPU</span><span>{humanBytes(p.memory_bytes)}</span></div>) ?? <Empty title="Süreç bilgisi yok" detail="Süreçler hâlâ taranıyor." />}</div>}
    {tab === 'Ports' && <div className="-mx-5"><PortsTable ports={listeners} full /></div>}
    {tab === 'Details' && <Definition rows={[['Çalıştırma kimliği', run.id], ['Kök PID', run.root_pid?.toString() ?? '—'], ['Süreç grubu', run.process_group_id?.toString() ?? '—'], ['Tür', kindName(run.kind ?? 'service')], ['Hazırlık', stateLabel(run.readiness ?? 'unknown')], ['Komut tanımı', run.command_definition_id ?? '—'], ['Yığın çalıştırması', run.stack_run_id ?? '—']]} />}
	{tab === 'Checks & Tests' && <ChecksPanel checks={checks} commands={commands} api={api} run={runCheck} busy={globalBusy} accepting={accepting} refresh={refresh} onEmpty={() => setTab('Overview')} />}
  </div><footer className={cn(drawerActions, 'flex-wrap items-center justify-end [&>*]:flex-none')}>{listeners[0] && <PortAction port={listeners[0]} className="min-h-9 px-3 text-[13px] [&_svg]:size-3" />}{isConnectorRun(run) ? <ConnectorManaged testId="drawer-connector-managed" className="px-2" /> : <button className={cn(button, buttonSmall)} data-testid="drawer-restart" onClick={() => action('restart')} disabled={busy || !accepting}><RefreshCw /> Yeniden başlat</button>}{running(run.status) && <button className={cn(button, buttonSmall, buttonDanger)} data-testid="drawer-stop" onClick={() => action('stop')} disabled={busy}><CircleStop /> Durdur</button>}</footer></aside></>
}

type DefinitionRow = [string, string] | [string, string, { copy?: boolean; testId?: string }]
function Definition({ rows, className }: { rows: DefinitionRow[]; className?: string }) {
  return <dl className={cn('m-0', className)}>{rows.map(row => {
    const [key, value, options] = row
    return <div className="mb-5 grid grid-cols-[105px_1fr]" key={key}><dt className="text-[12px] text-muted">{key}</dt><dd className="m-0 font-mono text-[12px] [overflow-wrap:anywhere]">{options?.copy ? <span className="flex min-w-0 items-start gap-2"><span className="min-w-0 flex-1">{value}</span><CopyButton named small text={value === '—' ? '' : value} label={`Kopyala: ${key}`} testId={options.testId} /></span> : value}</dd></div>
  })}</dl>
}
function Metric({ label, value, percent }: { label: string; value: string; percent: number }) { return <div className="mb-3 grid grid-cols-[55px_60px_1fr] items-center gap-2.5 text-[12px]"><span className="text-muted">{label}</span><strong className="font-semibold">{value}</strong><i className="h-[7px] overflow-hidden rounded-[3px] bg-inset"><b className="block h-full bg-muted" style={{ width: `${Math.min(100, percent)}%` }} /></i></div> }

function AgentDrawer({ agent, api, close, untrack, onLink }: { agent: AgentSession; api: AgentShellApi; close: () => void; untrack: () => Promise<void>; onLink: () => void }) {
  const [events, setEvents] = useState<AgentEvent[]>([])
  const [untracking, setUntracking] = useState(false)
  const [untrackError, setUntrackError] = useState('')
  const [next, setNext] = useState('')
  // Konuşmada yeni olay gelince (last_event_at değişir) ilk sayfa yeniden okunur.
  useEffect(() => {
    let cancelled = false
    api.agentEvents(agent.id).then(page => { if (!cancelled) { setEvents(page.events); setNext(page.next_cursor) } }).catch(() => undefined)
    return () => { cancelled = true }
  }, [api, agent.id, agent.last_event_at])
  const more = () => api.agentEvents(agent.id, next).then(page => { setEvents(current => [...current, ...page.events]); setNext(page.next_cursor) }).catch(() => undefined)
  return <><button className={drawerScrim} aria-label="Sohbet ayrıntılarını kapat" onClick={close} /><aside className={drawerShell} data-testid="agent-detail-drawer" aria-label="Sohbet ayrıntıları"><header className={drawerHead}><AgentHeading agent={agent} /><IconButton label="Sohbet ayrıntılarını kapat" onClick={close}><X /></IconButton></header><div className={drawerBody}><AgentDetail agent={agent} events={events} hasMore={!!next} onMore={() => void more()} screenshotHref={api.mode === 'demo' ? demoScreenshotHref : undefined} />{untrackError && <div className="mt-3 rounded-md border border-red-border bg-red-soft p-2 text-[12px] text-red-text" role="alert">{untrackError}</div>}</div><footer className={drawerActions}><button className={button} data-testid="agent-link-work-item" onClick={onLink}>Maddeye bağla</button><button className={cn(button, buttonDangerSubtle)} data-testid="agent-untrack" disabled={untracking} onClick={() => { setUntracking(true); setUntrackError(''); untrack().catch((e: unknown) => { setUntrackError(e instanceof Error ? e.message : 'Takipten çıkarılamadı'); setUntracking(false) }) }}>Takibi bırak</button></footer></aside></>
}

// Settings sayfasının bölümleri: sol gezinme bağlantıları ve her bölümün kart kimliği buradan türer.
const settingsSectionIDs = ['runtime', 'claude', 'mcp', 'env', 'http', 'storage', 'statuses', 'sprints', 'shutdown'] as const
type SettingsSectionID = typeof settingsSectionIDs[number]
const settingsAnchor = (id: SettingsSectionID) => `settings-${id}`

function SettingsSection({ id, title, subtitle, icon, iconClass, badge, action, danger, children }: { id: SettingsSectionID; title: string; subtitle?: React.ReactNode; icon?: React.ReactNode; iconClass?: string; badge?: React.ReactNode; action?: React.ReactNode; danger?: boolean; children?: React.ReactNode }) {
  return <section id={settingsAnchor(id)} aria-labelledby={`${settingsAnchor(id)}-title`} className={cn(card, 'scroll-mt-4 overflow-hidden', danger && 'border-red-border')}>
    <div className={cn('flex flex-wrap items-center gap-4 px-6 py-5 max-[620px]:px-4', !!children && 'border-b border-line-soft')}>
      {icon && <span className={cn('flex size-11 shrink-0 items-center justify-center rounded-[10px] [&_svg]:size-[22px]', iconClass)}>{icon}</span>}
      <div className="flex min-w-0 flex-[1_1_320px] flex-col gap-0.5">
        <h2 id={`${settingsAnchor(id)}-title`} className={cn('m-0 flex items-center gap-2 text-[18px] leading-[26px] font-bold', danger && 'text-red-text')}>{title}{badge}</h2>
        {subtitle && <div className="text-[13px] leading-[19px] text-muted">{subtitle}</div>}
      </div>
      {action}
    </div>
    {children}
  </section>
}

function SettingsNavLink({ id, label, dot, active, count, danger, onSelect }: { id: SettingsSectionID; label: string; dot: string; active: boolean; count?: React.ReactNode; danger?: boolean; onSelect: (id: SettingsSectionID) => void }) {
  return <a href={`#${settingsAnchor(id)}`} aria-current={active ? 'true' : undefined} className={cn('flex h-10 shrink-0 items-center gap-2.5 rounded-lg px-3 text-[14px] font-semibold whitespace-nowrap no-underline hover:bg-hover', danger ? 'text-red-text' : 'text-strong', active && 'bg-nav font-bold text-green-strong hover:bg-nav')} onClick={event => { event.preventDefault(); onSelect(id) }}>
    <span className={cn('size-2 shrink-0 rounded-full', dot)} />
    <span className="flex-1">{label}</span>
    {count !== undefined && <span className="text-[12px] font-normal text-faint">{count}</span>}
  </a>
}

function SettingsPage({ runtime, mode, api, onShutdown, onPhaseMapSaved }: { runtime?: RuntimeInfo; mode: AgentShellApi['mode']; api: AgentShellApi; onShutdown: () => void; onPhaseMapSaved?: () => void }) {
  const [active, setActive] = useState<SettingsSectionID>('runtime')
  // Kaydırırken vurgulanan bağlantı, ekranın üst kısmına gelen bölümü izler.
  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver(entries => {
      const hit = entries.filter(entry => entry.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
      const found = settingsSectionIDs.find(id => settingsAnchor(id) === hit?.target.id)
      if (found) setActive(found)
    }, { rootMargin: '-10% 0px -70% 0px' })
    for (const id of settingsSectionIDs) { const element = document.getElementById(settingsAnchor(id)); if (element) observer.observe(element) }
    return () => observer.disconnect()
  }, [])
  const select = (id: SettingsSectionID) => { setActive(id); document.getElementById(settingsAnchor(id))?.scrollIntoView({ behavior: 'smooth', block: 'start' }) }
  const clients = runtime?.mcp.clients ?? []
  const facts: Array<[string, string]> = [[mode === 'demo' ? 'Mod' : 'Örnek kimliği', mode === 'demo' ? 'Yalıtılmış demo verisi' : runtime?.instance_id ?? '—'], ['PID', runtime?.pid ? String(runtime.pid) : '—'], ['API', runtime?.api_url ?? '—'], ['Veritabanı', runtime?.database.path ?? '—']]
  const nav = (id: SettingsSectionID, label: string, dot: string, extra?: { count?: React.ReactNode; danger?: boolean }) => <SettingsNavLink id={id} label={label} dot={dot} active={active === id} onSelect={select} {...extra} />
  return <div className="grid items-start gap-6 @min-[860px]:grid-cols-[200px_minmax(0,1fr)]">
    <nav aria-label="Ayar bölümleri" className="flex gap-0.5 overflow-x-auto @min-[860px]:sticky @min-[860px]:top-4 @min-[860px]:flex-col @min-[860px]:overflow-visible">
      {nav('runtime', 'Sunucu', runtime?.status === 'running' ? 'bg-accent' : runtime?.status === 'stopping' ? 'bg-amber' : 'bg-line-strong')}
      {nav('claude', 'Claude Code', 'bg-transparent')}
      {nav('mcp', 'MCP istemcileri', clients.length ? 'bg-accent' : 'bg-line-strong', { count: runtime?.mcp.count ?? 0 })}
      {nav('env', 'Ortamlar', 'bg-transparent')}
      {nav('http', 'HTTP istekleri', 'bg-transparent')}
      {nav('storage', 'Temizlik', 'bg-transparent')}
      {nav('statuses', 'Durum eşlemesi', 'bg-transparent')}
      {nav('sprints', 'Sprintler', 'bg-transparent')}
      {nav('shutdown', 'Kapatma', 'bg-transparent', { danger: true })}
    </nav>
    <div className="flex min-w-0 flex-col gap-5">
      <SettingsSection id="runtime" title={mode === 'demo' ? 'Tarayıcı demo adaptörü' : 'AgentShell sunucusu'} icon={<Terminal />} iconClass="bg-green-soft text-green-strong"
        subtitle={<span className="inline-flex flex-wrap items-center gap-x-1.5 font-semibold"><Status value={runtime?.status ?? 'unknown'} className="text-[13px] font-semibold" /><span className="font-normal text-muted">· başlangıç: {runtime?.started_at ? new Date(runtime.started_at).toLocaleString('tr-TR') : '—'} · {runtime?.managed_runs ?? 0} yönetilen çalıştırma</span></span>}>
        <dl className="m-0 grid grid-cols-[repeat(auto-fit,minmax(300px,1fr))] max-[620px]:grid-cols-1">
          {facts.map(([key, value]) => <div className="flex min-w-0 flex-col gap-1 border-b border-line-soft px-6 py-3.5 last:border-b-0 max-[620px]:px-4" key={key}>
            <dt className="text-[12px] leading-[18px] font-semibold text-muted">{key}</dt>
            <dd className="m-0 flex min-w-0 items-center gap-2"><code className="min-w-0 flex-1 truncate font-mono text-[13px] leading-5 text-strong" title={value}>{value}</code><CopyButton text={value === '—' ? '' : value} label={`Kopyala: ${key}`} /></dd>
          </div>)}
        </dl>
      </SettingsSection>
      <SettingsSection id="claude" title="Claude Code" subtitle="Sohbetleri takip eden eklenti ve kanca" icon={<Bot />} iconClass="bg-amber-soft text-amber-text"><ClaudeCodeSettings api={api} /></SettingsSection>
      <SettingsSection id="mcp" title="MCP istemcileri" icon={<Network />} iconClass="bg-chip text-muted"
        badge={<><span className="sr-only"> ({runtime?.mcp.count ?? 0})</span><span aria-hidden="true" className="rounded-full bg-chip px-2 text-[12px] leading-[18px] font-bold text-secondary">{runtime?.mcp.count ?? 0}</span></>}
        subtitle={!runtime ? <><strong className="font-semibold text-strong">MCP durumu yükleniyor</strong>. Doğrulanmış sunucu durumu bekleniyor.</> : clients.length ? undefined : <><strong className="font-semibold text-strong">Bağlı MCP istemcisi yok</strong><span className="block">Sunucu çalışıyor, ama şu an canlı bağlantısı olan bir MCP istemcisi yok.</span></>}>
        {clients.length > 0 && <div>{clients.map(client => <article className="flex min-h-[66px] items-center gap-3 border-b border-line-soft px-6 py-3 last:border-b-0 max-[620px]:px-4" key={client.id}><span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-green-soft text-green-strong [&_svg]:size-4"><Terminal /></span><div className="flex min-w-0 flex-1 flex-col gap-0.5"><strong className="text-[14px]">{client.name}</strong><small className="text-[12px] text-muted">Köprü PID {client.pid ?? 'bilinmiyor'} · bağlantı süresi: {duration(client.connected_at)}</small></div><Status value="connected" /></article>)}</div>}
      </SettingsSection>
      <div id={settingsAnchor('env')} className={cn(card, 'scroll-mt-4 overflow-hidden')}><EnvironmentsPanel api={api} /></div>
      <SettingsSection id="http" title="HTTP istekleri"><HTTPHistorySetting api={api} /></SettingsSection>
      <SettingsSection id="storage" title="Temizlik"><RunRetentionSetting api={api} /></SettingsSection>
      <SettingsSection id="statuses" title="Jira durum eşlemesi" subtitle="Durum adı → faz (Maddeler tahtası)"><PhaseMapSetting api={api} onSaved={onPhaseMapSaved} /></SettingsSection>
      <SettingsSection id="sprints" title="Sprintler" subtitle="Takvim ayları; ad ve tarihler değiştirilebilir"><SprintSettings api={api} onSaved={onPhaseMapSaved} /></SettingsSection>
      <SettingsSection id="shutdown" title="Kapatma" danger
        subtitle={<span className="text-secondary">AgentShell sunucusunu durdurur. Yönetilen {runtime?.managed_runs ?? 0} çalıştırma{runtime?.api_url && /^https?:\/\//.test(runtime.api_url) ? <> ve {runtime.api_url.replace(/^https?:\/\//, '')} adresindeki panel</> : ' ve panel'} de onunla kapanır.</span>}
        action={<button className={cn(button, 'border-red bg-red font-bold text-on-primary hover:border-red hover:bg-red hover:brightness-95')} data-testid="open-shutdown" onClick={onShutdown} disabled={!runtime || runtime.status !== 'running'}><Power /> AgentShell'i durdur</button>} />
    </div>
  </div>
}

function ShutdownDialog({ data, close, confirm, busy, mode }: { data: Snapshot; close: () => void; confirm: () => void; busy: boolean; mode: AgentShellApi['mode'] }) {
  const activeRuns = data.runs.filter(run => running(run.status))
  return <><button className={modalScrim} aria-label="Kapatmayı iptal et" onClick={close} /><section className={modalShell} role="dialog" aria-modal="true" aria-labelledby="shutdown-title"><ModalClose /><span className={cn(modalIcon, modalIconDanger)}><Power /></span><h2 className={modalTitle} id="shutdown-title">AgentShell durdurulsun mu?</h2><p className={modalCopy}>{mode === 'demo' ? 'Bu yalnız yalıtılmış tarayıcı demosunu durdurur.' : 'Sunucu yönettiği bütün süreç gruplarını düzgünce durdurur, sonra panel API\'sini kapatır.'}</p><div className="shutdown-impact my-5 grid grid-cols-2 gap-2 [&>div]:rounded-[10px] [&>div]:bg-raised [&>div]:px-3.5 [&>div]:py-3 [&_strong]:block [&_strong]:text-[24px] [&_strong]:leading-8 [&_strong]:font-bold [&_span]:text-[13px] [&_span]:text-muted"><div><strong>{activeRuns.length}</strong><span>aktif çalıştırma</span></div><div><strong>{data.ports.length}</strong><span>dinlenen port</span></div></div>{activeRuns.length > 0 && <ul className="m-0 list-none overflow-hidden rounded-[10px] border border-line p-0 [&_li]:flex [&_li]:flex-col [&_li]:gap-1 [&_li]:border-b [&_li]:border-line-soft [&_li]:px-3.5 [&_li]:py-2.5 [&_li:last-child]:border-b-0 [&_span]:text-[13px] [&_span]:font-semibold [&_code]:truncate [&_code]:font-mono [&_code]:text-[12px] [&_code]:text-muted [&_em]:ml-2 [&_em]:font-mono [&_em]:text-[12px] [&_em]:font-normal [&_em]:text-green-strong [&_em]:not-italic">{activeRuns.slice(0, 5).map(run => <li key={run.id}><span>{run.label}{run.listeners?.length ? <em>{run.listeners.map(listener => `:${listener.port}`).join(' ')}</em> : null}</span><code>{run.command}</code></li>)}</ul>}<footer className={modalFoot}><button className={button} onClick={close} disabled={busy}>Vazgeç</button><button className={cn(button, buttonDanger)} data-testid="confirm-shutdown" onClick={confirm} disabled={busy}><Power />{busy ? 'Durduruluyor…' : 'Sunucuyu ve çalıştırmaları durdur'}</button></footer></section></>
}

function StackPrerequisitesDialog({ request, close }: { request: PrerequisiteRequest; close: () => void }) {
	return <><button className={modalScrim} aria-label="Önkoşul başlatmayı iptal et" onClick={close} /><section className={cn(modalShell, '[&_.modal-icon]:border-green-border [&_.modal-icon]:bg-green-soft [&_.modal-icon]:text-green')} role="dialog" aria-modal="true" aria-labelledby="prereq-title" data-testid="stack-prerequisites-dialog"><ModalClose /><span className={cn(modalIcon, modalIconSafe)}><Boxes /></span><h2 className={modalTitle} id="prereq-title">Önkoşul yığınlar başlatılsın mı?</h2><p className={modalCopy}><strong>{request.stack.name}</strong>, bu yığınlar yeterince ayağa kalkana kadar bekler. Bu yığın durunca onlar durdurulmaz.</p><ul className="my-4 flex list-none flex-col gap-2 p-0">{request.needed.map(item => <li className="flex items-baseline justify-between rounded-md border border-line bg-surface px-3 py-2.5" key={item.id}><strong className="text-[12px]">{item.name}</strong><span className="text-[12px] text-muted">{item.up_count}/{item.total_count} ayakta · {Math.round(item.wait_timeout_ms / 1000)} sn</span></li>)}</ul><footer className={modalFoot}><button className={button} onClick={close}>Vazgeç</button><button className={cn(button, buttonPrimary)} data-testid="confirm-start-prerequisites" onClick={request.confirm}>Onları başlat</button></footer></section></>
}

// ConfirmDialog silme ve "yine de durdur" gibi tek soruluk onaylar için ortak penceredir.
function ConfirmDialog({ id, title, icon, cancelLabel, body, note, confirmLabel, busyLabel, busy, close, confirm, testId, confirmTestId }: { id: string; title: string; icon: React.ReactNode; cancelLabel: string; body: React.ReactNode; note?: string; confirmLabel: string; busyLabel: string; busy: boolean; close: () => void; confirm: () => void; testId: string; confirmTestId: string }) {
	return <><button className={modalScrim} aria-label={cancelLabel} onClick={close} /><section className={modalShell} role="dialog" aria-modal="true" aria-labelledby={id} data-testid={testId}><ModalClose /><span className={cn(modalIcon, modalIconDanger)}>{icon}</span><h2 className={modalTitle} id={id}>{title}</h2><p className={modalCopy}>{body}</p>{note && <div className="mt-[18px] rounded-md border border-line bg-surface p-3 text-[12px] leading-[1.55] text-muted">{note}</div>}<footer className={modalFoot}><button className={button} onClick={close} disabled={busy}>Vazgeç</button><button className={cn(button, buttonDanger)} data-testid={confirmTestId} onClick={confirm} disabled={busy}>{icon}{busy ? busyLabel : confirmLabel}</button></footer></section></>
}

function DeleteSavedDialog({ target, close, confirm, busy }: { target: DeleteTarget; close: () => void; confirm: () => void; busy: boolean }) {
	const command = target.type === 'command'
	return <ConfirmDialog id="delete-title" title={command ? 'Kayıtlı komut silinsin mi?' : 'Yığın silinsin mi?'} icon={<Trash2 />} cancelLabel="Silmeyi iptal et" body={<><strong>{target.item.name}</strong> kayıtlı katalogdan kaldırılacak.</>} note={command ? 'Eski çalıştırmalar, günlükler ve geçmiş kayıtları kalır. Bir yığının kullandığı komut, o yığından çıkarılmadan silinemez.' : 'Yığındaki komutlar kalır. Yalnız kayıtlı gruplama silinir.'} confirmLabel={command ? 'Komutu sil' : 'Yığını sil'} busyLabel="Siliniyor…" busy={busy} close={close} confirm={confirm} testId="delete-saved-dialog" confirmTestId="confirm-delete-saved" />
}

function KeepStopDialog({ command, close, confirm }: { command: SavedCommand; close: () => void; confirm: () => void }) {
	return <ConfirmDialog id="keep-stop-title" title={`${command.name} durdurulsun mu?`} icon={<Square />} cancelLabel="Durdurmayı iptal et" body={<>Yığınlar durunca <strong>{command.name}</strong> çalışmaya devam eder. Yine de durdurulsun mu?</>} confirmLabel="Yine de durdur" busyLabel="Durduruluyor…" busy={false} close={close} confirm={confirm} testId="keep-stop-dialog" confirmTestId="confirm-keep-stop" />
}

function StoppedScreen({ mode }: { mode: AgentShellApi['mode'] }) {
  return <main className="flex min-h-screen flex-col items-center justify-center px-[30px] py-[30px] text-center" role="status"><div className="flex size-16 items-center justify-center rounded-xl border border-line-strong bg-raised text-muted [&_svg]:size-7"><Unplug /></div><h1 className="mt-[22px] mb-2 text-2xl">{mode === 'demo' ? 'Demo sunucusu durdu' : 'AgentShell durdu'}</h1><p className="m-0 max-w-[500px] text-[12px] leading-[1.6] text-muted">{mode === 'demo' ? 'Yalıtılmış demo adaptörünü sıfırlamak için sayfayı yenile.' : 'Sunucu ve AgentShell\'in yönettiği bütün süreçler durdu. Bu sayfanın artık canlı bağlantısı yok.'}</p>{mode === 'live' && <code className="mt-5 rounded-md border border-line-strong bg-raised px-3.5 py-2.5 font-mono text-[12px] text-terminal-text">./start.sh</code>}</main>
}

export default function App() {
  const [theme, setTheme] = useState<Theme>(() => document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light')
  const [api, setApi] = useState<AgentShellApi | null>(null)
  const [fallback, setFallback] = useState<string>()
  usePageScroll()
  const [data, setData] = useState(empty)
  // İlk anlık görüntü gelene kadar sayfalar boş veriyle (sahte sıfırlar, "boş" durumları) çizilmez.
  const [loaded, setLoaded] = useState(false)
  const [runtime, setRuntime] = useState<RuntimeInfo>()
  const [page, setPageState] = useState<Page>(() => parseLocation(window.location.pathname).page)
  const [workspaceSlug, setWorkspaceSlug] = useState<string | null>(() => parseLocation(window.location.pathname).workspaceSlug)
  const [sidebar, setSidebar] = useState(false)
  const [sidebarPinned, setSidebarPinned] = useState(readSidebarPinned)
  const narrow = useNarrowViewport()
  // Dar ekranda sabitlenmiş kenar çubuğu içeriğe yer bırakmak için ray olarak durur; kayıtlı tercih değişmez.
  const sidebarOpen = sidebarPinned && !narrow
  const [selected, setSelected] = useState<Run | null>(null)
  const [agents, setAgents] = useState<AgentSession[]>([])
  const [agentsLoaded, setAgentsLoaded] = useState(false)
  const [selectedAgentID, setSelectedAgentID] = useState('')
  // Sohbet sayfası (/agents/{kimlik}): açık konuşmanın kimliği; Yeni sohbet penceresi ve (madde sayfasından açıldıysa) anahtarı.
  const [chatID, setChatID] = useState(() => parseLocation(window.location.pathname).agentID ?? '')
  const loungeDraft = useRef<LoungeDraft>({ text: '', replyTo: null, picked: new Map() })
  // back gelinen yerdir; geçmişte yoksa (adres doğrudan açıldıysa) boştur.
  const [back, setBack] = useState(() => place().back)
  // Yığın grafı sayfası (/stacks/{kimlik}/graph).
  const [graphStackID, setGraphStackID] = useState(() => parseLocation(window.location.pathname).stackGraphID ?? '')
  // Pazar yeri (/marketplace/...): alt yol ve bekleyen kurulum istekleri (kenar çubuğu rozeti ve Agents sayfasındaki "senden bekleyen" sayısı).
  const [marketRest, setMarketRest] = useState(() => parseLocation(window.location.pathname).marketplaceRest ?? '')
  const [pendingInstalls, setPendingInstalls] = useState<MarketplaceInstall[]>([])
  const [pendingApprovals, setPendingApprovals] = useState<PendingApproval[]>([])
  const [newChat, setNewChat] = useState<{ workItem?: string; request?: AgentRequest } | null>(null)
  const [flowTick, setFlowTick] = useState(0)
  const [board, setBoard] = useState<WorkBoard | null>(null)
  // Madde sayfası (/work-items/{ANAHTAR}): açık maddenin anahtarı.
  // Work items tahtasının sprint süzgeci (current, 2026-12, all); seçim tarayıcıda saklanır. suggestBoard süzgeçsiz tahtadır (madde önerileri ve başlıklar için).
  const [workSprint, setWorkSprintState] = useState(readWorkSprint)
  const [suggestBoard, setSuggestBoard] = useState<WorkBoard | null>(null)
  const itemTitles = useMemo(() => new Map(workItemSuggestions(suggestBoard ?? board).map(item => [item.key, item.title])), [suggestBoard, board])
  const titleOf = (key: string) => itemTitles.get(key)
  const calendarHref = `${buildPath(workspaceSlug, 'work-items')}?view=day`
  const [workItemKey, setWorkItemKey] = useState(() => parseLocation(window.location.pathname).workItemKey ?? '')
  const [workTick, setWorkTick] = useState(0)
  const [createWorkOpen, setCreateWorkOpen] = useState(false)
  const [linkTarget, setLinkTarget] = useState<{ agent: AgentSession | WorkAgent; canRemove?: boolean } | null>(null)
  const workThrottle = useRef<ReturnType<typeof createTrailingThrottle> | null>(null)
  const workspaceIDRef = useRef<string | null>(null)
	const [selectedCommandID, setSelectedCommandID] = useState('')
	const [selectedStackID, setSelectedStackID] = useState('')
	const [selectedCheckID, setSelectedCheckID] = useState('')
	const [checkReturnID, setCheckReturnID] = useState('')
	const [testView, setTestView] = useState<CheckDetailView>('request')
	const [commandParentStackID, setCommandParentStackID] = useState('')
	const [deleteTarget, setDeleteTarget] = useState<DeleteTarget | null>(null)
	const [dockerStatus, setDockerStatus] = useState<DockerStatus>()
	const [keepStopTarget, setKeepStopTarget] = useState<SavedCommand | null>(null)
	const [composeOpen, setComposeOpen] = useState(false)
  const [tab, setTab] = useState<DetailTab>('Overview')
  const [busy, setBusy] = useState('')
  const [query, setQuery] = useState('')
  const [error, setError] = useState<string>()
  const [shutdownOpen, setShutdownOpen] = useState(false)
  const [shutdownRequested, setShutdownRequested] = useState(false)
  const [workspaceCreateOpen, setWorkspaceCreateOpen] = useState(false)
  const [workspaceManageOpen, setWorkspaceManageOpen] = useState(false)
  const [promoteRun, setPromoteRun] = useState<Run | null>(null)
  const [promotionReceipt, setPromotionReceipt] = useState<PromoteRunResult | null>(null)
  const [collectionOpen, setCollectionOpen] = useState(false)
	const [stackOpen, setStackOpen] = useState(false)
	const [editStackID, setEditStackID] = useState('')
  const [parameterRequest, setParameterRequest] = useState<ParameterRequest | null>(null)
  const [worktreeCommandID, setWorktreeCommandID] = useState('')
  // Penceresi kapatılmış bir isteğin reddi. error her yenilemede silindiği için ayrı tutulur ve kullanıcı kapatana dek kalır.
  const [lateError, setLateError] = useState('')
  const [prereqRequest, setPrereqRequest] = useState<PrerequisiteRequest | null>(null)
  const [gateRequest, setGateRequest] = useState<StackGateRequest | null>(null)
  const shutdownPollFailures = useRef(0)
  const quietCatalogUntil = useRef(0)
	// Sayfa her zaman adresten okunur (popstate): ileri gitmek, geri dönmek ve bildirimden gelmek aynı yoldan geçer.
	const setPage = useCallback((next: Page) => openPlace(buildPath(workspaceSlug, next)), [workspaceSlug])
	const openMarketplace = useCallback((rest: string) => openPlace(buildPath(workspaceSlug, 'marketplace', undefined, undefined, undefined, rest)), [workspaceSlug])
	const openWorkItem = useCallback((key: string) => openPlace(buildPath(workspaceSlug, 'work-items', undefined, undefined, key)), [workspaceSlug])
	// Doğrudan açılmış madde sayfasının dönüşü: yedeklenen tahta sorgusuyla (süzgeç, sprint, sekme, görünüm) /work-items'a gider.
	const openBoard = useCallback(() => openPlace(`${buildPath(workspaceSlug, 'work-items')}${savedBoardQuery()}`), [workspaceSlug])
	const openChat = useCallback((id: string) => openPlace(buildPath(workspaceSlug, 'agents', id)), [workspaceSlug])
	// Sohbet sayfasının sol listesi: başka konuşmaya geçince geri düğmesi yine sohbetlere gelinen yere döner.
	const switchChat = useCallback((id: string) => openPlace(buildPath(workspaceSlug, 'agents', id), { beside: true }), [workspaceSlug])
	const openStackGraph = useCallback((id: string) => {
		openPlace(buildPath(workspaceSlug, 'stacks', undefined, id))
		setSelectedStackID('')
	}, [workspaceSlug])
	// Bilinmeyen statü çipi: Ayarlar'ın durum eşlemesi bölümüne gider ve kaydırır.
	const openStatusMap = useCallback(() => {
		setPage('settings')
		window.setTimeout(() => document.getElementById('settings-statuses')?.scrollIntoView({ block: 'start' }), 120)
	}, [setPage])
	const openPluginSettings = useCallback(() => {
		setPage('settings')
		window.setTimeout(() => document.getElementById('settings-claude')?.scrollIntoView({ block: 'start' }), 120)
	}, [setPage])
	const pluginUsable = useCallback(async () => { const { plugin } = await api!.claudeCodeIntegration(); return plugin.installed && plugin.enabled !== 'missing' && plugin.enabled !== 'false' }, [api])
	const readJira = useCallback((item: BoardItem) => requestJiraRead(item, (id, text) => api!.sendChat(id, text), text => navigator.clipboard.writeText(text)), [api])
	const setWorkspace = useCallback((projectID: string | null, nextPage?: Page) => {
		const project = projectID ? data.projects.find(item => item.id === projectID) : undefined
		const slug = project ? projectSlug(project, data.projects) : null
		openPlace(buildPath(slug, nextPage ?? page), { beside: !nextPage })
	}, [data.projects, page])
	const openCommand = (id: string, parentStackID = '') => {
		setCommandParentStackID(parentStackID)
		setSelectedCommandID(id)
	}
	const closeCommand = () => {
		setSelectedCommandID('')
		setCommandParentStackID('')
	}
	const openCheck = (check: CheckDefinition, view: CheckDetailView = 'request') => {
		setSelectedCheckID(check.id)
		setTestView(view)
	}
	const openCheckOwner = (check: CheckDefinition) => {
		setCheckReturnID(check.id)
		setSelectedCheckID('')
		if (check.owner_type === 'stack') {
			setSelectedStackID(check.owner_id)
			return
		}
		if (check.owner_type === 'command') {
			openCommand(check.owner_id)
			return
		}
		const owned = data.runs.find(run => run.id === check.owner_id) ?? data.history.find(run => run.id === check.owner_id)
		if (owned) {
			setSelected(owned)
			setTab('Overview')
		}
	}
	const backToCheck = () => {
		const id = checkReturnID
		setSelectedStackID('')
		setEditStackID('')
		closeCommand()
		setSelected(null)
		setCheckReturnID('')
		if (id) setSelectedCheckID(id)
	}
	const backToParentStack = () => {
		if (!commandParentStackID) return
		const parentID = commandParentStackID
		setSelectedCommandID('')
		setCommandParentStackID('')
		setSelectedStackID(parentID)
	}

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try { window.localStorage.setItem('agentshell.theme', theme) } catch { /* storage may be unavailable */ }
    const background = getComputedStyle(document.documentElement).getPropertyValue('--bg').trim()
    if (background) document.querySelector('meta[name="theme-color"]')?.setAttribute('content', background)
  }, [theme])
  // Mac uygulamasının çentikteki izin adası cevabı bununla verir: imza anahtarı yalnız panelin deposundadır.
  useEffect(() => {
    const app = window as { agentshellDecide?: (id: string, allow: boolean) => Promise<void>; webkit?: { messageHandlers?: { island?: { postMessage(code: string): void } } } }
    const island = app.webkit?.messageHandlers?.island
    if (api && island) app.agentshellDecide = (id, allow) => api.decidePermission(id, allow, code => island.postMessage(code))
  }, [api])
  useEffect(() => { resolveApi().then(result => { setApi(result.api); setFallback(result.fallbackReason) }) }, [])
	useEffect(() => {
		const initial = parseLocation(window.location.pathname)
		const target = buildPath(initial.workspaceSlug, initial.page, initial.agentID, initial.stackGraphID, initial.workItemKey, initial.marketplaceRest)
		if (window.location.pathname !== target) window.history.replaceState(window.history.state, '', target)
		setPageState(initial.page)
		setWorkspaceSlug(initial.workspaceSlug)
		setChatID(initial.agentID ?? '')
		setGraphStackID(initial.stackGraphID ?? '')
		setWorkItemKey(initial.workItemKey ?? '')
		setMarketRest(initial.marketplaceRest ?? '')
		const onPopState = () => {
			const route = parseLocation(window.location.pathname)
			setPageState(route.page)
			setWorkspaceSlug(route.workspaceSlug)
			setChatID(route.agentID ?? '')
			setGraphStackID(route.stackGraphID ?? '')
			setWorkItemKey(route.workItemKey ?? '')
			setMarketRest(route.marketplaceRest ?? '')
			setTarget(loungeTarget(window.location.search))
			setBack(place().back)
		}
		window.addEventListener('popstate', onPopState)
		return () => window.removeEventListener('popstate', onPopState)
	}, [])
	useEffect(() => {
		if (!workspaceSlug || !data.projects.length) return
		if (projectForSlug(data.projects, workspaceSlug)) return
		window.history.replaceState(window.history.state, '', buildPath(null, page, chatID || undefined, graphStackID || undefined, workItemKey || undefined, marketRest || undefined))
		setWorkspaceSlug(null)
	}, [data.projects, page, workspaceSlug, chatID, graphStackID, workItemKey, marketRest])
  useEffect(() => {
    // Escape en üstteki katmanı kapatır: önce açık pencere, yoksa çekmece. Kapatma, örtünün kendi Cancel davranışıdır.
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return
      const target = [...document.querySelectorAll<HTMLButtonElement>('.modal-scrim')].at(-1) ?? [...document.querySelectorAll<HTMLButtonElement>('.drawer-scrim')].at(-1)
      target?.click()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  // Anlık görüntü olay başına yeniden okunur; yüklemeler tek sırada koşar ki geç biten eski yanıt taze veriyi ezmesin.
  // Son yanıt gövdeleri megabaytlarca yer tutar; yalnız onları gösteren ekranlarda istenir.
  const httpResults = page === 'http' || !!selectedStackID
  const loadSnapshot = useCallback(async () => { if (!api) return; try { const [snapshot, runtimeInfo, docker] = await Promise.all([api.getSnapshot(httpResults), api.getRuntime(), api.getDockerStatus().catch(() => undefined)]); setData(snapshot); setRuntime(runtimeInfo); setDockerStatus(docker); setLoaded(true); setError(undefined) } catch (e) { if (!shutdownRequested) setError(e instanceof Error ? e.message : 'Veriler yüklenemedi') } }, [api, shutdownRequested, httpResults])
  const reload = useMemo(() => createSingleFlight(loadSnapshot), [loadSnapshot])
  // Ajan listesi anlık görüntüden ayrı yüklenir: hook olayları sık gelir ve yalnız bu liste yenilenmelidir.
  const reloadPending = useCallback(async () => {
    if (!api) return
    try { setPendingInstalls(pendingOf(await api.marketplaceInstalls('pending'))) } catch { /* istek listesi alınamazsa eskisi kalır */ }
    // Bekleyen bağlayıcı onayları (yazan araç çağrıları): kartın açılacağı kurulu örnek bağlayıcı listesinden bulunur.
    try {
      const approvals = await api.connectorApprovals()
      const owners = approvals.length > 0 ? new Map((await api.connectors().catch(() => [])).map(item => [item.alias, item.instance_id])) : new Map<string, string>()
      setPendingApprovals(approvals.filter(item => item.status === 'pending').map(item => ({ ...item, instance_id: owners.get(item.alias) })))
    } catch { /* onay listesi alınamazsa eskisi kalır */ }
  }, [api])
  const reloadAgents = useCallback(async () => { if (!api) return; try { setAgents(await api.listAgents(true, workspaceIDRef.current ?? undefined)) } catch { /* ajan listesi alınamazsa eskisi kalır */ } finally { setAgentsLoaded(true) } }, [api])
  // Pano ve madde sayfası agent olaylarında yenilenir; olaylar sık geldiği için 1 sn'lik geç bir kısıtlamayla toplanır.
  const reloadBoard = useCallback(async () => {
    if (!api) return
    try {
      const project = workspaceIDRef.current ?? undefined
      setBoard(await api.listWorkItems(project, workSprint))
      // Süzgeç açıkken madde önerileri ve başlıklar için süzgeçsiz tahta da okunur.
      setSuggestBoard(workSprint === 'all' ? null : await api.listWorkItems(project, 'all'))
    } catch { /* pano alınamazsa eskisi kalır */ }
  }, [api, workSprint])
  const setWorkSprint = useCallback((ref: string) => { writeWorkSprint(ref); setWorkSprintState(ref) }, [])
  useEffect(() => {
    const throttle = createTrailingThrottle(() => { void reloadBoard(); setWorkTick(tick => tick + 1) }, 1000)
    workThrottle.current = throttle
    return () => { throttle.cancel(); workThrottle.current = null }
  }, [reloadBoard])
  const [lounge, setLounge] = useState<LoungeSnapshot | null>(null)
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const { list: starred, toggle: toggleFavorite, reload: reloadFavorites } = useFavorites(api, setError)
  const [wantedRequest, setWantedRequest] = useState<{ collection: string; request: string } | null>(null)
  const requestShown = useCallback(() => setWantedRequest(null), [])
  // serverConnects sunucuya yeniden bağlanma sayısıdır: güncelleme çoğu zaman yeniden başlatmayla gelir.
  const [serverConnects, setServerConnects] = useState(0)
  const [loungeSeen, setLoungeSeen] = useState(readLoungeSeen)
  const [target, setTarget] = useState(() => loungeTarget(window.location.search))
  const [notices, setNotices] = useState(noticePermission)
  const askNotices = () => void askNoticePermission().then(setNotices)
  // Hedef bir kez gösterilir: adres sadeleşir, yenileyince pencere yeniden açılmaz.
  const dropTarget = useCallback(() => { setTarget(null); window.history.replaceState(window.history.state, '', window.location.pathname) }, [])
  const markLoungeSeen = useCallback((seen: LoungeSeen) => { writeLoungeSeen(seen); setLoungeSeen(seen) }, [])
  // Bu pencerede görülenler sunucuya da yazılır; ulaşmayan kayıt yeniden bağlanınca bir daha gider.
  useEffect(() => {
    if (!api || !loungeSeen.upTo) return
    const timer = window.setTimeout(() => void api.saveLoungeSeen(loungeSeen).catch(() => { /* yeniden bağlanınca */ }), EVENT_DEBOUNCE_MS)
    return () => window.clearTimeout(timer)
  }, [api, loungeSeen, serverConnects])
  // Okunamayan Meydan paneli bozmaz: eldeki mesajlar kalır, sonraki olay yeniden dener.
  const reloadLounge = useMemo(() => createSingleFlight(async () => { if (api) try { setLounge(await api.lounge()) } catch { /* sonraki olay */ } }), [api])
  useEffect(() => { if (!api || runtime?.status === 'stopped') return; reload(); void reloadLounge(); const soonPending = createDebounced(() => void reloadPending(), EVENT_DEBOUNCE_MS); const soonLounge = createDebounced(() => void reloadLounge(), EVENT_DEBOUNCE_MS); const off = api.subscribe(event => {
    if (event === 'lounge' || event === 'agent' || event === 'reconnect') soonLounge.call()
    if (event === 'reconnect') setServerConnects(count => count + 1)
    if (event === 'agent' || event === 'reconnect') { void reloadAgents(); workThrottle.current?.call() }
    if (event === 'connector_approval') soonPending.call()
    if (event === 'marketplace' || event === 'reconnect' || event === undefined) void reloadPending()
    if (event === 'favorites' || event === 'reconnect') void reloadFavorites()
    if (event === 'flows' || event === 'reconnect') setFlowTick(tick => tick + 1)
    if (event === 'favorites' || event === 'flows' || event === 'lounge' || event === 'agent' || event === 'connector_call' || event === 'connector_approval' || event === 'connectors_changed') return
    if (Date.now() < quietCatalogUntil.current && event !== 'run' && event !== 'runtime') return
    reload()
  }, notices === 'granted' ? notice => showNotice(notice, openPlace) : undefined); return () => { soonPending.cancel(); soonLounge.cancel(); off() } }, [api, reload, reloadAgents, reloadFavorites, reloadLounge, reloadPending, runtime?.status, notices])
  // Bekleyen kurulum istekleri: açılışta ve her 15 sn'de bir okunur (ajan istek açınca 'marketplace' olayı da yeniler).
  useEffect(() => {
    if (!api || runtime?.status === 'stopped') return
    void reloadPending()
    const timer = window.setInterval(() => void reloadPending(), 15000)
    return () => window.clearInterval(timer)
  }, [api, reloadPending, runtime?.status])
  useEffect(() => {
    if (!api || !shutdownRequested || runtime?.status === 'stopped') return
    const poll = window.setInterval(() => api.getRuntime().then(value => { shutdownPollFailures.current = 0; setRuntime(value) }).catch(() => { shutdownPollFailures.current += 1; if (shutdownPollFailures.current >= 3) setRuntime(current => current ? { ...current, status: 'stopped', mcp: { count: 0, clients: [] } } : current) }), 300)
    return () => window.clearInterval(poll)
  }, [api, runtime?.status, shutdownRequested])

  const perform = async (id: string, call: () => Promise<void>) => { setBusy(id); try { await call(); await reload() } catch (e) { setError(e instanceof Error ? e.message : 'İşlem başarısız') } finally { setBusy('') } }
  const patchStack = async (stack: Stack, input: Partial<Stack>) => {
    if (!api) return
    quietCatalogUntil.current = Date.now() + 800
    try {
      const updated = await api.updateStack(stack.id, input)
      setData(current => ({ ...current, stacks: current.stacks.map(item => item.id === updated.id ? { ...item, ...updated } : item) }))
    } catch (e) {
      quietCatalogUntil.current = 0
      setError(e instanceof Error ? e.message : 'İşlem başarısız')
      await reload()
    }
  }
  const accepting = runtime?.status === 'running'
  const favoriteCommand = (command: SavedCommand) => api && perform(command.id, () => api.updateCommand(command.id, { favorite: !command.favorite }).then(() => undefined))
  const favoriteStack = (stack: Stack) => api && perform(stack.id, () => api.updateStack(stack.id, { favorite: !stack.favorite }).then(() => undefined))
	const saveStack = (stack: Stack, input: Partial<Stack>) => {
		if (!api) return
		const keys = Object.keys(input)
		if (keys.length > 0 && keys.every(key => key === 'environment' || key === 'env')) {
			void patchStack(stack, input)
			return
		}
		perform(stack.id, () => api.updateStack(stack.id, input).then(() => undefined))
	}
	const saveCommand = (command: SavedCommand, input: Partial<SavedCommand>) => {
		if (!api) return
		perform(command.id, () => api.updateCommand(command.id, input).then(() => undefined))
	}
  const commandAction = (command: SavedCommand, action: 'start' | 'stop' | 'restart') => {
    if (!api || (action !== 'stop' && !accepting)) return
    // stop_policy keep: stack durdurunca ayakta kalan launcher'ı elle durdurmak ayrıca onay ister.
    if (action === 'stop' && command.driver === 'docker' && command.docker?.stop_policy === 'keep') { setKeepStopTarget(command); return }
    const execute = (parameters?: Record<string, string>) => perform(command.id, () => api.commandAction(command.id, action, parameters))
    if (action !== 'stop' && command.parameters?.length) {
      setParameterRequest({ title: `${action === 'restart' ? 'Yeniden başlat' : command.kind === 'task' ? 'Çalıştır' : 'Başlat'}: ${command.name}`, commands: [command], submit: values => execute(values[command.id]) })
      return
    }
    execute()
  }
  const confirmKeepStop = () => {
    const target = keepStopTarget
    setKeepStopTarget(null)
    if (api && target) perform(target.id, () => api.commandAction(target.id, 'stop'))
  }
  const recreateCommand = (command: SavedCommand) => {
    if (!api || !accepting) return
    perform(command.id, () => api.recreateCommand(command.id))
  }
  const stackParameterCommands = (stack: Stack, action: 'start' | 'restart', commandIDs?: string[]) => {
    const members = stack.members ?? stack.commands ?? []
    const byID = new Map(members.map(member => [member.command_id, member]))
    const included = new Set<string>()
    const include = (id: string) => {
      if (included.has(id)) return
      included.add(id)
      byID.get(id)?.depends_on?.forEach(include)
    }
    ;(commandIDs ?? members.map(member => member.command_id)).forEach(include)
    return [...included].flatMap(id => {
      const command = data.commands.find(candidate => candidate.id === id)
      const member = byID.get(id)
      const active = member?.can_stop ?? running(member?.status ?? command?.status)
      return command?.parameters?.length && (action === 'restart' || !active) ? [command] : []
    })
  }
  const stackAction = (stack: Stack, action: 'start' | 'stop' | 'restart', commandIDs?: string[], environment?: string) => {
    if (!api || (action !== 'stop' && !accepting)) return
    const execute = (parameters?: Record<string, Record<string, string>>, startPrerequisites = false, skipChecks = false): Promise<void> => perform(stack.id, async () => {
      try {
        await api.stackAction(stack.id, action, commandIDs, parameters, startPrerequisites, environment, skipChecks)
      } catch (error) {
        if (action !== 'stop' && isStackGateError(error)) {
          setGateRequest({
            stack, action, failed: error.failed_checks,
            retry: () => void execute(parameters, startPrerequisites),
            force: () => void execute(parameters, startPrerequisites, true),
            openRun: runID => { const run = [...data.runs, ...data.history].find(item => item.id === runID); if (run) select(run, 'Logs'); else void api.getSnapshot().then(next => { const found = [...next.runs, ...next.history].find(item => item.id === runID); if (found) select(found, 'Logs') }) },
          })
          return
        }
        if (!startPrerequisites && action !== 'stop' && isPrerequisiteError(error)) {
          setPrereqRequest({
            stack,
            action,
            commandIDs,
            parameters,
            needed: error.needed_stacks ?? [],
            confirm: () => { setPrereqRequest(null); execute(parameters, true) },
          })
          return
        }
        throw error
      }
    })
    if (action !== 'stop') {
      const parameterCommands = stackParameterCommands(stack, action, commandIDs)
      if (parameterCommands.length) {
        setParameterRequest({ title: `${action === 'restart' ? 'Yeniden başlat' : 'Başlat'}: ${stack.name}`, commands: parameterCommands, submit: values => { void execute(values) } })
        return
      }
    }
    void execute()
  }
	const checkAction = (check: CheckDefinition, draft?: Partial<CheckInput>) => {
		if (!api || !accepting) return
		const definition = draft ? { ...check, ...draft } : check
		const execute = (parameters?: Record<string, string>) => perform(check.id, () => api.runCheck(check.id, parameters, draft).then(() => undefined))
		const command = definition.kind === 'command' ? data.commands.find(item => item.id === definition.command_id) : undefined
		if (command?.parameters?.length) {
			setParameterRequest({ title: `Çalıştır: ${definition.name}`, commands: [command], submit: values => execute(values[command.id]) })
			return
		}
		execute()
	}
  const runAction = (run: Run, action: 'stop' | 'restart') => {
    if (!api || (action !== 'stop' && !accepting)) return
	if (action === 'restart' && run.check_definition_id) {
		const check = data.checks.find(candidate => candidate.id === run.check_definition_id)
		if (check) {
			checkAction(check)
			return
		}
	}
    if (action === 'restart' && run.command_definition_id) {
      const command = data.commands.find(candidate => candidate.id === run.command_definition_id)
      if (command && usesLauncherForm(run, command)) {
        commandAction(command, 'restart')
        return
      }
    }
    perform(run.id, () => action === 'stop' ? api.stopRun(run.id) : api.restartRun(run.id))
  }
  const runAgain = (run: Run) => {
    if (!api || !accepting) return
	const check = data.checks.find(candidate => candidate.id === run.check_definition_id)
	if (check) {
		checkAction(check)
		return
	}
    const command = data.commands.find(candidate => candidate.id === run.command_definition_id)
    if (command && usesLauncherForm(run, command)) {
      commandAction(command, 'restart')
      return
    }
    perform(run.id, () => api.restartRun(run.id))
  }
	const deleteSaved = async () => {
		if (!api || !deleteTarget) return
		const target = deleteTarget
		setBusy(target.item.id)
		try {
			if (target.type === 'command') await api.deleteCommand(target.item.id)
			else await api.deleteStack(target.item.id)
			if (target.type === 'command' && selectedCommandID === target.item.id) closeCommand()
			if (target.type === 'stack' && selectedStackID === target.item.id) setSelectedStackID('')
			setDeleteTarget(null)
			await reload()
		} catch (e) {
			setDeleteTarget(null)
			setError(e instanceof Error ? e.message : 'Kayıt silinemedi')
		} finally { setBusy('') }
	}
  const workspace = projectForSlug(data.projects, workspaceSlug)
  const workspaceID = workspace?.id ?? null
  workspaceIDRef.current = workspaceID
  useEffect(() => { void reloadAgents(); void reloadBoard() }, [workspaceID, reloadAgents, reloadBoard])
  const selectedAgent = agents.find(agent => agent.id === selectedAgentID)
  // Hızlı "Takipten çıkar" (Agents sayfası ve sohbet listesi): isteğe bağlı olarak panelden çalışan turu durdurur, bırakır, listeyi yeniler ve "Geri al" bildirimi gösterir.
  // Bırakmak kalıcı silme değildir; geri alma aynı takip ucuyla yeniden takibe alır (madde bağı ve geçmiş olduğu gibi kalır).
  const [undo, setUndo] = useState<UndoState | null>(null)
  const untrackAgents: UntrackFn = useCallback(async (list, options) => {
    if (!api) return
    if (options.stop) await Promise.all(list.filter(agent => agent.web_run && (agent.effective_state === 'working' || agent.effective_state === 'needs_approval')).map(agent => api.interruptChat(agent.id).catch(() => undefined)))
    await Promise.all(list.map(agent => api.untrackAgent(agent.id)))
    await reloadAgents()
    setUndo({ ids: list.map(agent => agent.id), text: list.length === 1 ? `${agentTitle(list[0])} takipten çıkarıldı` : `${list.length} ajan takipten çıkarıldı` })
  }, [api, reloadAgents])
  const undoUntrack = useCallback(async () => {
    const ids = undo?.ids ?? []
    setUndo(null)
    if (!api || !ids.length) return
    await Promise.all(ids.map(id => api.trackAgent(id).catch(() => undefined)))
    await reloadAgents()
  }, [api, undo, reloadAgents])
  const chatAgent = chatID ? agents.find(agent => agent.id === chatID) : undefined
  // Sohbet sayfası tam genişliktir: kabuk başlığı ve sayfa dolgusu yok, üç sütun görüntü alanını doldurur.
  const chatFull = page === 'agents' && !!chatID && !!chatAgent
  const view = scopeSnapshot(data, workspaceID)
  const savePromotion = async (input: PromoteRunInput) => {
    if (!api || !promoteRun) return
    setBusy(`promote-${promoteRun.id}`)
    try { const result = await api.promoteRun(promoteRun.id, input); setPromotionReceipt(result); setPromoteRun(null); await reload() }
    catch (e) { setError(e instanceof Error ? e.message : 'Komut kaydedilemedi') }
    finally { setBusy('') }
  }
  const createProjectForPromotion = async (input: ProjectInput) => {
    if (!api) throw new Error('API hazır değil')
    const existing = data.projects.find(project => project.root_path === input.root_path)
    if (existing) return existing
    const created = await api.createProject(input)
    await reload()
    return created
  }
  const createCollectionForPromotion = async (input: CollectionInput) => {
    if (!api) throw new Error('API hazır değil')
    const scope = input.project_id ?? ''
    const existing = data.collections.find(collection => (collection.project_id ?? '') === scope && collection.name.toLowerCase() === input.name.toLowerCase())
    if (existing) return existing
    const created = await api.createCollection({ ...input, sort_order: data.collections.filter(collection => (collection.project_id ?? '') === scope).length })
    await reload()
    return created
  }
  const createCollection = async (name: string) => {
    if (!api || !workspaceID) return
    setBusy('create-collection')
    try { await api.createCollection({ name, project_id: workspaceID, sort_order: data.collections.filter(item => item.project_id === workspaceID).length }); setCollectionOpen(false); await reload() }
    catch (e) { setError(e instanceof Error ? e.message : 'Koleksiyon oluşturulamadı') }
    finally { setBusy('') }
  }
  const createWorkspace = async (input: ProjectInput) => {
    if (!api) return
    setBusy('create-workspace')
    try {
      const created = await api.createProject(input)
      const slug = projectSlug(created, [...data.projects, created])
      setWorkspaceCreateOpen(false)
      setWorkspaceManageOpen(false)
      await reload()
      openPlace(buildPath(slug, 'dashboard'))
    } catch (e) { setError(e instanceof Error ? e.message : 'Çalışma alanı oluşturulamadı') }
    finally { setBusy('') }
  }
	const createStack = async (input: StackInput) => {
		if (!api) return
		setBusy('create-stack')
		try {
			const created = await api.createStack(input)
			setStackOpen(false)
			setSelectedStackID(created.id)
			setEditStackID(created.id)
			await reload()
		} catch (e) { setError(e instanceof Error ? e.message : 'Yığın oluşturulamadı') }
		finally { setBusy('') }
	}
  const shutdown = async () => { if (!api) return; setBusy('runtime-shutdown'); try { await api.shutdownRuntime(); setShutdownOpen(false); setShutdownRequested(true); setSelected(null); setRuntime(current => current ? { ...current, status: 'stopping' } : current) } catch (e) { setError(e instanceof Error ? e.message : 'Kapatma başarısız') } finally { setBusy('') } }
  const select = (run: Run, selectedTab: DetailTab = 'Overview') => { setSelected(run); setTab(selectedTab) }
  // Pazar yeri örnek sayfasındaki nesne bağlantıları: yığın çekmecesi, koleksiyon (Services), diğerleri launcher/komut çekmecesi; günlükler launcher'ın çalışma kaydının Logs sekmesidir.
  const openMarketplaceObject = (object: MarketplaceObject) => {
    if (object.kind === 'stack') { setSelectedStackID(object.id); return }
    if (object.kind === 'collection') { setPage('services'); return }
    openCommand(object.id)
  }
  const openMarketplaceLogs = (object: MarketplaceObject) => {
    const run = mainRuns(data.runs).find(item => item.command_definition_id === object.id) ?? mainRuns(data.history).find(item => item.command_definition_id === object.id)
    if (run) select(run, 'Logs'); else openCommand(object.id)
  }
  const titles: Record<Page, [string, string]> = {
    dashboard: ['Ana sayfa', workspace ? `${workspace.name} çalışma alanı` : 'Yerel ortamına genel bakış'],
    'work-items': ['Maddeler', workspace ? `${workspace.name} çalışma alanı` : "Maddelerin durumu, sıradaki işi ve yolculuğu; takipteki sohbetler ve sen yazarsın. Turuncu sayı: senden bir şey bekleyen madde."],
    lounge: ['Meydan', "Ajanların ve senin yazdığın ortak sohbet: kim neyle uğraşıyor, kime ne lazım."],
    agents: ['Ajanlar', workspace ? `${workspace.name} çalışma alanı` : 'Kod ajanı sohbetleri ve ne yaptıkları'],
    flows: ['Akışlar', 'Arkada bakan ajanlar: nöbetçilerin ve senin kurduğun akışların adımları, modeli ve düşünme düzeyi.'],
    usage: ['Kullanım', 'Hangi sohbet, nöbetçi ve akış adımı Claude\'u ne kadar kullanıyor, sınırlar ne kadar yakın.'],
    runs: ['Aktif çalıştırmalar', workspace ? `${workspace.name} çalışma alanı` : 'AgentShell\'in yönettiği süreçler'],
    ports: ['Dinlenen portlar', workspace ? `${workspace.name} çalışma alanı` : 'localhost üzerinden erişilen servisler'],
    logs: ['Canlı günlükler', workspace ? `${workspace.name} çalışma alanı` : 'Açık portu olan servislerin kabuk çıktısını izle'],
    history: ['Komut geçmişi', workspace ? `${workspace.name} çalışma alanı` : 'Her komut, çıkış kodu ve süresi'],
    services: ['Kayıtlı servisler', workspace ? `${workspace.name} çalışma alanı` : 'Tekrar kullanılan, uzun süre çalışan geliştirme servisleri'],
    tasks: ['Kayıtlı görevler', workspace ? `${workspace.name} çalışma alanı` : 'Derlemeler, testler ve tek seferlik komutlar'],
    tests: ['Testler', workspace ? `${workspace.name} çalışma alanı` : 'Yığın, kayıtlı komut ve çalıştırmalardaki HTTP ve görev testleri'],
    http: ['HTTP koleksiyonları', workspace ? `${workspace.name} çalışma alanı` : 'Kayıtlı API istekleri; değişkenler yığın ortamından doldurulur'],
    stacks: ['Yığınlar', workspace ? `${workspace.name} çalışma alanı` : 'Bütün bir ortamı başlat ve durdur'],
    marketplace: ['Pazar yeri', workspace ? `${workspace.name} çalışma alanı` : 'Paketleri keşfet, onayla ve yönet'],
    settings: ['Ayarlar', workspace ? `${workspace.name} çalışma alanı` : 'Sunucu kimliği, entegrasyonlar, ortamlar ve kapatma'],
  }
  const filter = <T extends { name?: string; label?: string; command?: string; tags?: string[] }>(items: T[]) => items.filter(i => `${i.name} ${i.label} ${i.command} ${(i.tags ?? []).join(' ')}`.toLowerCase().includes(query.toLowerCase()))
  const commands = filter(view.commands)
	const selectedCommand = data.commands.find(command => command.id === selectedCommandID)
	const worktreeCommand = data.commands.find(command => command.id === worktreeCommandID)
	const worktrees: WorktreeActions = { runs: data.runs, commands: data.commands, busy, stop: run => runAction(run, 'stop'), restart: run => runAction(run, 'restart'), start: command => setWorktreeCommandID(command.id) }
	const selectedStack = data.stacks.find(stack => stack.id === selectedStackID)
	const graphStack = graphStackID ? data.stacks.find(stack => stack.id === graphStackID) : undefined
	const graphNameOf = (stack: Stack, id: string) => (stack.members ?? stack.commands ?? []).find(member => member.command_id === id)?.name ?? data.commands.find(command => command.id === id)?.name ?? id
	// Grafın üyeleri: canlı durum (memberDisplayState), çalışıyor mu ve launcher kaydı.
	const graphMembers = (stack: Stack) => (stack.members ?? stack.commands ?? []).map(member => {
		const command = data.commands.find(item => item.id === member.command_id) ?? member.command
		return { id: member.command_id, name: graphNameOf(stack, member.command_id), state: memberDisplayState(member, command), external: (member.lifecycle_mode ?? command?.lifecycle_mode) === 'external', docker: command?.driver === 'docker', depends_on: member.depends_on, wait_for: member.wait_for, wait_timeout_ms: member.wait_timeout_ms, command, active: member.can_stop ?? running(member.status) }
	})
	const selectedCheck = data.checks.find(check => check.id === selectedCheckID)
	const checkReturn = data.checks.find(check => check.id === checkReturnID)
	const commandParentStack = data.stacks.find(stack => stack.id === commandParentStackID)
	const checkCatalog = { stacks: data.stacks, commands: data.commands, runs: [...data.runs, ...data.history.filter(run => !data.runs.some(item => item.id === run.id))] }
	const checkBack = checkReturn ? { label: checkReturn.name, action: backToCheck } : undefined

  // Geri düğmesinde yazan ad: madde anahtarı, sohbetin adı ya da sayfanın başlığı.
  namePlace(() => {
    if (page === 'work-items') return workItemKey || (new URLSearchParams(window.location.search).get('view') === 'day' ? 'Takvim' : titles[page][0])
    if (page === 'agents' && chatID) return [...lounge?.members ?? [], ...lounge?.closed ?? []].find(member => member.session_id === chatID)?.nickname || (chatAgent ? agentTitle(chatAgent) : 'Sohbet')
    return graphStack?.name ?? titles[page][0]
  })
  // Doğrudan açılmış ayrıntı sayfası bir üst listesine döner.
  const pageBack = back ? { name: back.name, go: goBack } : workItemKey ? { name: titles['work-items'][0], go: openBoard } : graphStackID ? { name: titles.stacks[0], go: () => setPage('stacks') } : chatID ? { name: titles.agents[0], go: () => setPage('agents') } : undefined

  if (runtime?.status === 'stopped') return <StoppedScreen mode={api?.mode ?? 'live'} />

  const toggleSidebarPin = () => setSidebarPinned(current => {
    const next = !current
    writeSidebarPinned(next)
    return next
  })

  // Aramada ya da kullanımda görülen sohbet takipte olmayabilir: önce takibe alınır, yoksa sayfası "bulunamadı" der. Başka bir çalışma alanının da
  // olabilir; o yüzden bütün alanlar açıkken gösterilir.
  const openFoundChat = async (id: string) => {
    if (agents.some(agent => agent.id === id)) return openChat(id)
    // Başka alanda zaten takipteyse yeniden eklenmez: ekleme kapalı sohbetin bitiş zamanını değiştirir.
    const tracked = await api?.listAgents(true).catch(() => [])
    if (!tracked?.some(agent => agent.id === id)) await api?.addLoungeMember(id).catch(() => undefined) // bu makinede yoksa sohbet sayfası söyler
    openPlace(buildPath(null, 'agents', id))
    await reloadAgents()
  }
  // openHit aramada bulunan kaydın yerini açar.
  const openHit = (kind: SearchKind, hit: SearchHit) => {
    if (kind === 'work_item') return openWorkItem(hit.id)
    if (kind === 'chat') return void openFoundChat(hit.session_id || hit.id)
    openPlace(`${buildPath(workspaceSlug, 'lounge')}?${kind === 'page' ? `page=${hit.id}` : `message=${hit.message_id || hit.id}`}`)
  }
  // calendarProps takvimin iki yerinde, sayfada ve Meydan'daki pencerede aynıdır.
  const calendarProps = { projectID: workspaceID ?? undefined, lounge, agents, titleOf, onOpenItem: openWorkItem, onRefresh: reloadLounge }
  const asks = asksOf(lounge, Date.now())
  // Favorilerin adı kaydın güncel adıdır; kayıt listede değilse yıldızlandığı andaki ad kalır.
  const requestOf = (id: string) => data.http_collections?.flatMap(collection => collection.requests ?? []).find(request => request.id === id)
  const favorites = starred.map((item): Favorite => {
    if (item.kind === 'item') return { ...item, title: `${item.id} · ${titleOf(item.id) || item.title}` }
    const agent = item.kind === 'chat' ? agents.find(other => other.id === item.id) : undefined
    return { ...item, title: (agent ? agentTitle(agent) : item.kind === 'http' ? requestOf(item.id)?.name : '') || item.title }
  })
  const openFavorite = ({ kind, id }: Favorite) => {
    if (kind === 'item') return openWorkItem(id)
    if (kind === 'chat') return openChat(id)
    if (kind !== 'http') return openPlace(`${buildPath(workspaceSlug, 'lounge')}?${kind}=${id}`)
    const request = requestOf(id)
    if (!request) return setError('Bu istek artık yok, silinmiş olabilir.')
    setWantedRequest({ collection: request.collection_id, request: id })
    // Başka bir çalışma alanının isteği yalnız bütün alanlar açıkken listelenir.
    openPlace(buildPath(view.http_collections?.some(collection => collection.id === request.collection_id) ? workspaceSlug : null, 'http'))
  }
  // finds ⌘K listesinin aradığı kayıtlardır; liste kapalıyken hesaplanmaz.
  const isStarred = (kind: FavoriteKind, id: string) => starred.some(item => item.kind === kind && item.id === id)
  const items = [...new Map((suggestBoard ?? board)?.groups.flatMap(group => group.items).map(item => [item.key, item])).values()]
  const records: Find[] = !shortcutsOpen ? [] : [
    ...items.map(item => ({ id: `item/${item.key}`, label: `${item.key} · ${item.title}`, where: 'madde', group: 'Maddeler', starred: isStarred('item', item.key), open: () => openWorkItem(item.key) })),
    ...agents.map(agent => ({ id: `chat/${agent.id}`, label: agentTitle(agent), where: ['sohbet', agent.work_item].filter(Boolean).join(' · '), group: 'Sohbetler', starred: isStarred('chat', agent.id), open: () => openChat(agent.id) })),
    ...data.commands.map(command => ({ id: `command/${command.id}`, label: command.name, where: command.kind === 'task' ? 'görev' : 'servis', group: 'Servisler ve görevler', starred: command.favorite, open: () => openCommand(command.id) })),
    ...data.stacks.map(stack => ({ id: `stack/${stack.id}`, label: stack.name, where: 'yığın', group: 'Yığınlar', starred: stack.favorite, open: () => setSelectedStackID(stack.id) })),
    ...(data.http_collections ?? []).flatMap(collection => (collection.requests ?? []).map(request => ({ id: `http/${request.id}`, label: request.name, where: `HTTP isteği · ${collection.name}`, group: 'HTTP istekleri', starred: isStarred('http', request.id), open: () => openFavorite({ kind: 'http', id: request.id, title: request.name }) }))),
  ]
  // Meydan'ın yıldızlı kayıtları ve listelerde artık olmayan favoriler de aranır.
  const favoriteFinds: Record<FavoriteKind, [string, string]> = { item: ['madde', 'Maddeler'], chat: ['sohbet', 'Sohbetler'], http: ['HTTP isteği', 'HTTP istekleri'], message: ['Meydan mesajı', 'Meydan'], page: ['Meydan sayfası', 'Meydan'] }
  const finds: Find[] = !shortcutsOpen ? [] : [...favorites.filter(item => !records.some(record => record.id === `${item.kind}/${item.id}`)).map((item): Find => ({ id: `${item.kind}/${item.id}`, label: item.title, where: favoriteFinds[item.kind][0], group: favoriteFinds[item.kind][1], starred: true, open: () => openFavorite(item) })), ...records]
  return <AsksProvider ids={askingChats(asks)}><FavoritesProvider value={{ list: starred, toggle: toggleFavorite }}><ConnectorPageContext.Provider value={() => openMarketplace('installed')}><div className={cn('app-shell group/shell min-h-screen', `runtime-${runtime?.status ?? 'loading'}`, sidebarOpen ? 'sidebar-pinned' : 'sidebar-collapsed')} data-testid="app-shell">
    <Sidebar favorites={{ items: favorites, onOpen: openFavorite, onRemove: toggleFavorite }} onShortcuts={() => setShortcutsOpen(true)} loungeCount={loungeUnread(lounge, loungeSeen) + asks.length} asking={asks.some(ask => ask.kind === 'approval')} agentCount={activeAgentCount(agents)} workCount={board?.waiting_count ?? 0} page={page} setPage={setPage} open={sidebar} close={() => setSidebar(false)} runtime={runtime} mode={api?.mode ?? 'live'} pinned={sidebarOpen} onTogglePin={toggleSidebarPin} data={data} workspaceID={workspaceID} onWorkspace={id => setWorkspace(id)} onNewWorkspace={() => setWorkspaceCreateOpen(true)} onManageWorkspaces={() => setWorkspaceManageOpen(true)} marketRest={marketRest} pendingInstalls={pendingInstalls.length} pendingApprovals={pendingApprovals.length} onMarketplace={openMarketplace} />
    <main className={cn('main ml-0 min-h-screen min-[881px]:group-[.sidebar-pinned]/shell:ml-60 min-[881px]:group-[.sidebar-collapsed]/shell:ml-16', chatFull && 'flex h-screen flex-col', page === 'flows' && 'min-[880px]:flex min-[880px]:h-screen min-[880px]:flex-col')}>
      {!chatFull && <PageHeader
        hideTitle={page === 'agents' || workItemKey !== ''}
        back={pageBack}
        title={titles[page][0]}
        subtitle={titles[page][1]}
        leading={<IconButton className="!hidden !size-11 max-[880px]:!inline-flex" label="Menüyü aç" onClick={() => setSidebar(true)}><Menu /></IconButton>}
        actions={<div className="flex flex-wrap items-center gap-2">
          <div id={PAGE_ACTIONS_ID} className="flex flex-wrap items-center gap-2" />
          {/* Arama yalnız listeyi süzdüğü sayfalarda, All Runs yalnız Dashboard'da (tasarımdaki gibi). */}
          {searchPages.includes(page) && <label className="flex h-11 items-center gap-2 rounded-lg border border-line bg-surface px-3.5 text-muted focus-within:border-blue max-[880px]:hidden"><Search className="size-[18px]" /><input className="h-full w-[200px] border-0 bg-transparent text-[14px] text-strong outline-none placeholder:text-faint" aria-label="Ara" placeholder="Ara…" value={query} onChange={e => setQuery(e.target.value)} /></label>}
          {page === 'dashboard' && <button className={cn(button, buttonPrimary, 'max-[620px]:!w-11 max-[620px]:!px-0 max-[620px]:!text-[0px]')} data-testid="all-runs" aria-label="Tüm aktif çalıştırmaları gör" onClick={() => setPage('runs')}><Activity /> Tüm çalıştırmalar</button>}
          <IconButton className="!size-11" testId="theme-toggle" label={`${theme === 'light' ? 'Koyu' : 'Açık'} temaya geç`} pressed={theme === 'dark'} onClick={() => setTheme(current => current === 'light' ? 'dark' : 'light')}>{theme === 'light' ? <Sun /> : <Moon />}</IconButton>
          <IconButton className="!size-11 max-[620px]:!hidden" label="Ayarları aç" onClick={() => setPage('settings')}><Settings /></IconButton>
        </div>}
      />}
      {api?.mode === 'live' && <VersionBanner signal={serverConnects} hasDraft={() => !!(loungeDraft.current.text.trim() || loungeDraft.current.files?.length)} />}
      <NoticeBanner snapshot={lounge} permission={notices} onAsk={askNotices} />
      <DiskBanner disk={runtime?.disk} />
      {data.commands.some(command => command.driver === 'docker') && <DockerBanner status={dockerStatus} />}
      {runtime?.status === 'stopping' && <div className="mx-6 mb-4 flex items-center gap-2.5 rounded-md border border-amber-border bg-amber-soft px-3 py-[9px] text-[11px] text-amber-text max-[620px]:mx-3.5 max-[620px]:mb-3 [&_svg]:size-[15px] [&_svg]:animate-spin" role="status"><RefreshCw /><span><strong>AgentShell durduruluyor.</strong> Yönetilen süreçler kapanırken yeni başlatma yapılamaz.</span></div>}
      {fallback && <div className="mx-6 mb-4 flex items-center gap-2.5 rounded-md border border-blue-border bg-blue-soft px-3 py-[9px] text-[11px] text-blue-text max-[620px]:mx-3.5 max-[620px]:mb-3 [&_svg]:size-[15px]" role="status"><Sparkles /><span><strong>Demo verisi.</strong> Canlı sunucu verisi gösterilmiyor ({fallback}). İşlemler yalıtılmış tarayıcı demosunda kalır.</span></div>}
      {(lateError || error) && <div className="mx-6 mb-4 flex items-center justify-between gap-2.5 rounded-md border border-red-border bg-red-soft px-3 py-[9px] text-[11px] text-red-text max-[620px]:mx-3.5 max-[620px]:mb-3" role="alert"><span className="max-h-40 min-w-0 overflow-auto whitespace-pre-wrap [overflow-wrap:anywhere]">{lateError || error}</span>{lateError ? <button className="border-0 bg-transparent text-inherit underline" onClick={() => setLateError('')}>Kapat</button> : <button className="border-0 bg-transparent text-inherit underline" onClick={reload}>Tekrar dene</button>}</div>}
      <div className={cn('@container', chatFull ? 'flex min-h-0 flex-1 flex-col' : 'px-6 pb-8 max-[620px]:px-3.5 max-[620px]:pb-5', page === 'flows' && 'min-[880px]:flex min-[880px]:min-h-0 min-[880px]:flex-1 min-[880px]:flex-col min-[880px]:px-0 min-[880px]:pb-0')} data-testid={chatFull ? 'chat-shell' : undefined}>
		{!loaded && !error ? <PageLoading /> : <>
		{page === 'dashboard' && <Dashboard data={view} select={select} runAction={runAction} runAgain={runAgain} busy={busy} navigate={setPage} promote={setPromoteRun} accepting={accepting} commandAction={commandAction} recreateCommand={recreateCommand} stackAction={stackAction} openCommand={command => openCommand(command.id)} openStack={stack => setSelectedStackID(stack.id)} workspaceName={workspace?.name} />}
        {page === 'work-items' && api && (workItemKey
          ? <WorkItemPage api={api} itemKey={workItemKey} titleOf={titleOf} refreshToken={workTick} onChanged={() => void reloadBoard()} onOpenItem={openWorkItem} onMapStatus={openStatusMap} onOpenChat={agent => openChat(agent.id)} onNewChat={() => setNewChat({ workItem: workItemKey })} screenshotHref={api.mode === 'demo' ? demoScreenshotHref : undefined} />
          : <WorkBoardPage board={board} who={board && <WhoView api={api} board={suggestBoard ?? board} lounge={lounge} onOpenItem={openWorkItem} />} day={(blocked, showBlocked) => <WorkDayView api={api} {...calendarProps} blocked={blocked} onShowBlocked={showBlocked} onOpenChat={openChat} onOpenLounge={next => openPlace(`${buildPath(workspaceSlug, 'lounge')}?${next.kind}=${next.id}`)} />} sprint={workSprint} onSprint={setWorkSprint} onOpen={openWorkItem} onMapStatus={openStatusMap} onReadJira={readJira} onLink={agent => setLinkTarget({ agent, canRemove: false })} onCreate={() => setCreateWorkOpen(true)} onNewChat={() => setNewChat({})} onOpenChat={agent => openChat(agent.id)} />)}
        {page === 'agents' && (chatID
          ? chatAgent
            ? <ChatPage api={api!} agent={chatAgent} agents={agents} onUntrack={untrackAgents} theme={theme} onToggleTheme={() => setTheme(current => current === 'light' ? 'dark' : 'light')} onSwitch={switchChat} onNewChat={() => setNewChat({})} itemStatus={chatAgent.work_item ? (board?.groups.flatMap(group => group.items).find(item => item.key === chatAgent.work_item)?.status || undefined) : undefined} leading={<IconButton className="!hidden !size-9 max-[880px]:!inline-flex" label="Menüyü aç" onClick={() => setSidebar(true)}><Menu /></IconButton>} backLabel={pageBack!.name} onBack={pageBack!.go} onOpenItem={chatAgent.work_item ? () => openWorkItem(chatAgent.work_item as string) : undefined} onDetails={() => setSelectedAgentID(chatAgent.id)} />
            : <section className="rounded-[7px] border border-line bg-glass p-6 text-center text-[12px] text-muted shadow-card" data-testid="chat-missing">{agentsLoaded ? 'Sohbet bulunamadı ya da takipte değil.' : 'Yükleniyor…'}<div className="mt-3"><button type="button" className={button} onClick={() => setPage('agents')}>Ajanlar</button></div></section>
          : <AgentsPage agents={agents} onOpen={agent => openChat(agent.id)} onNewChat={() => setNewChat({})} onDetails={agent => setSelectedAgentID(agent.id)} onLink={agent => setLinkTarget({ agent })} onUntrack={untrackAgents} loadLastMessage={id => api!.agentLastMessage(id)} pluginUsable={pluginUsable} onOpenPluginSettings={openPluginSettings} pendingInstalls={pendingInstalls} pendingApprovals={pendingApprovals} onOpenApproval={approval => approval.instance_id && openMarketplace(approvalPath(approval.instance_id, approval.id))} approvalHref={approval => buildPath(workspaceSlug, 'marketplace', undefined, undefined, undefined, approval.instance_id ? approvalPath(approval.instance_id, approval.id) : 'installed')} onOpenInstall={install => openMarketplace(`installs/${encodeURIComponent(install.id)}`)} installHref={install => buildPath(workspaceSlug, 'marketplace', undefined, undefined, undefined, `installs/${encodeURIComponent(install.id)}`)} />)}
        {page === 'flows' && api && <FlowsPage api={api} refreshToken={flowTick} watchers={lounge?.watchers} onTell={() => setNewChat({ request: FLOW_REQUEST })} />}
        {page === 'usage' && api && <UsagePage api={api} onOpenChat={openFoundChat} />}
        {isRunTab(page) && <div className={cn(segmented, 'mb-4')} role="tablist" aria-label="Çalıştırmalar">{runTabs.map(([id, label]) => <button key={id} type="button" role="tab" aria-selected={page === id} data-testid={`runs-tab-${id}`} className={cn(segmentItem, page === id && segmentItemActive)} onClick={() => openPlace(buildPath(workspaceSlug, id), { beside: true })}>{label}</button>)}</div>}
        {page === 'lounge' && api && <LoungePage api={api} snapshot={lounge} waitingItems={loungeWaiting(board)} onOpenItem={openWorkItem} onOpenChat={openChat} calendarHref={calendarHref} calendar={close => <WorkDayDialog href={calendarHref} onOpenPage={() => openPlace(calendarHref)} onClose={close} api={api} {...calendarProps} onOpenChat={openChat} onOpenLounge={next => { close(); setTarget(next) }} />} kept={loungeDraft} onRefresh={reloadLounge} onSeen={markLoungeSeen} target={target} onTargetShown={dropTarget} onAskNotices={askNotices} />}
        {page === 'runs' && <Panel title={`${filter(view.runs).filter(r => running(r.status)).length} aktif çalıştırma`}><div>{filter(view.runs).filter(r => running(r.status)).map(r => <RunCard key={r.id} run={r} select={tab => select(r, tab)} act={a => runAction(r, a)} busy={busy === r.id} accepting={accepting} />)}</div></Panel>}
        {page === 'ports' && <Panel title={`${view.ports.length} dinlenen port`}><PortsTable ports={view.ports} full /></Panel>}
        {page === 'logs' && api && <LogsPage data={view} api={api} workspaceLocked={!!workspaceID} />}
        {page === 'history' && <><p className="mt-0 mb-4 text-[14px] leading-5 text-muted"><strong className="text-strong">{view.history.length} komut</strong></p><HistoryTable runs={filter(view.history)} onSelect={select} onRunAgain={runAgain} onPromote={setPromoteRun} accepting={accepting} full /></>}
		{page === 'services' && <TaggedCommandGrid noun="services" worktrees={worktrees} commands={commands.filter(c => c.kind === 'service')} recreate={recreateCommand} onAddFromCompose={() => setComposeOpen(true)}collections={workspaceID ? view.collections : undefined} busy={busy} accepting={accepting} action={commandAction} favorite={favoriteCommand} open={command => openCommand(command.id)} onAddCollection={workspace && workspaceKind(workspace) === 'product' ? () => setCollectionOpen(true) : undefined} />}
		{page === 'tasks' && <TaggedCommandGrid noun="tasks" worktrees={worktrees} commands={commands.filter(c => c.kind === 'task')} recreate={recreateCommand}collections={workspaceID ? view.collections : undefined} busy={busy} accepting={accepting} action={commandAction} favorite={favoriteCommand} open={command => openCommand(command.id)} onAddCollection={workspace && workspaceKind(workspace) === 'product' ? () => setCollectionOpen(true) : undefined} />}
		{page === 'tests' && <TestsPage data={view} query={query} busy={busy} accepting={accepting} run={checkAction} open={openCheck} openOwner={openCheckOwner} />}
		{page === 'http' && api && <HTTPCollectionsPage data={view} api={api} busy={busy} accepting={accepting} refresh={reload} openStack={stack => { setEditStackID(''); setSelectedStackID(stack.id) }} openTests={() => setPage('tests')} projects={data.projects} workspaceID={workspaceID ?? undefined} wanted={wantedRequest} onShown={requestShown} />}
		{page === 'stacks' && graphStack && <StackGraphPage stack={graphStack} stacks={data.stacks} members={graphMembers(graphStack)} busy={busy === graphStack.id} accepting={accepting} nameOf={id => graphNameOf(graphStack, id)} onOpenGraph={openStackGraph} onOpenLauncher={id => openCommand(id)} onStackAction={action => stackAction(graphStack, action)} onMemberAction={commandAction} onOrchestration={() => { setEditStackID(graphStack.id); setSelectedStackID(graphStack.id) }} />}
		{page === 'marketplace' && api && <MarketplacePage api={api} rest={marketRest} go={openMarketplace} onOpenObject={openMarketplaceObject} onOpenLogs={openMarketplaceLogs} />}
		{page === 'stacks' && graphStackID && !graphStack && <section className={cn(card, 'p-6 text-center text-[13px] text-muted')} data-testid="stack-graph-missing">Bu yığın bulunamadı.<div className="mt-3"><button type="button" className={button} onClick={() => setPage('stacks')}>Yığınlar</button></div></section>}
		{page === 'stacks' && !graphStackID && <><PageActions><button className={cn(button, buttonPrimary)} data-testid="new-stack" onClick={() => setStackOpen(true)}><Plus /> Yeni yığın</button></PageActions><div className="grid grid-cols-[repeat(auto-fill,minmax(min(420px,100%),1fr))] gap-4">{filter(view.stacks).map(s => <StackCard key={s.id} stack={s} commands={data.commands} workspaceID={workspaceID} busy={busy === s.id} accepting={accepting} action={a => stackAction(s, a)} favorite={() => favoriteStack(s)} remove={() => setDeleteTarget({ type: 'stack', item: s })} open={() => { setEditStackID(''); setSelectedStackID(s.id) }} openGraph={() => openStackGraph(s.id)} />)}</div></>}
        {page === 'settings' && api && <SettingsPage runtime={runtime} mode={api.mode} api={api} onShutdown={() => setShutdownOpen(true)} onPhaseMapSaved={() => void reloadBoard()} />}
		</>}
      </div>
    </main>
    {api && <ApprovalDialog members={approvalsToOpen(asks, chatFull ? chatID : '')} now={Date.now()} api={api} onDone={reloadLounge} onOpenItem={openWorkItem} onOpenChat={openChat} />}
    {undo && <UndoToast undo={undo} onUndo={() => void undoUntrack()} onDismiss={() => setUndo(null)} />}
    {createWorkOpen && api && <CreateWorkItemDialog onClose={() => setCreateWorkOpen(false)} onCreate={async (key, title) => { await api.createWorkItem(key, title); await reloadBoard(); openWorkItem(key) }} />}
    {newChat && api && <NewChatDialog api={api} workItemKey={newChat.workItem} request={newChat.request} onClose={() => setNewChat(null)} onStarted={async id => { await Promise.all([reloadAgents(), reloadBoard()]); openChat(id) }} />}
    {linkTarget && api && <LinkWorkItemDialog agent={linkTarget.agent} suggestions={workItemSuggestions(suggestBoard ?? board)} canRemove={linkTarget.canRemove} onClose={() => setLinkTarget(null)} onLink={async key => { await api.setAgentWorkItem(linkTarget.agent.id, key); await Promise.all([reloadBoard(), reloadAgents()]); setWorkTick(tick => tick + 1) }} />}
    {selectedAgent && api && <AgentDrawer agent={selectedAgent} api={api} onLink={() => setLinkTarget({ agent: selectedAgent })} close={() => setSelectedAgentID('')} untrack={async () => { await api.untrackAgent(selectedAgent.id); setSelectedAgentID(''); await reloadAgents() }} />}
    {selected && api && <DetailDrawer run={selected} tab={tab} setTab={setTab} close={() => { setSelected(null); setCheckReturnID('') }} back={checkBack} checks={data.checks.filter(check => check.owner_type === 'run' && check.owner_id === selected.id)} commands={data.commands} api={api} action={a => runAction(selected, a)} runCheck={checkAction} busy={busy === selected.id} globalBusy={busy} accepting={accepting} refresh={reload} />}
	{selectedCheck && api && <TestDrawer check={selectedCheck} ownerLabel={checkOwnerLabel(selectedCheck, checkCatalog)} commands={data.commands} httpRequests={flattenHTTPRequests(data.http_collections)} api={api} close={() => setSelectedCheckID('')} openOwner={() => openCheckOwner(selectedCheck)} runCheck={checkAction} busy={busy} accepting={accepting} refresh={reload} initialView={testView} />}
	{selectedCommand && api && <CommandDrawer command={selectedCommand} project={data.projects.find(project => project.id === selectedCommand.project_id)} projects={data.projects} workspaceID={workspaceID} collection={data.collections.find(collection => collection.id === selectedCommand.collection_id)} checks={data.checks.filter(check => check.owner_type === 'command' && check.owner_id === selectedCommand.id)} commands={data.commands} api={api} close={() => { closeCommand(); setCheckReturnID('') }} back={commandParentStack ? { label: commandParentStack.name, action: backToParentStack } : checkBack} action={action => commandAction(selectedCommand, action)} recreate={() => recreateCommand(selectedCommand)} runCheck={checkAction} remove={() => setDeleteTarget({ type: 'command', item: selectedCommand })} save={input => saveCommand(selectedCommand, input)} busy={busy === selectedCommand.id} globalBusy={busy} accepting={accepting} refresh={reload} />}
	{selectedStack && api && <StackDrawer stack={selectedStack} stacks={data.stacks} commands={data.commands} project={data.projects.find(project => project.id === selectedStack.project_id)} projects={data.projects} workspaceID={workspaceID} collection={data.collections.find(collection => collection.id === selectedStack.collection_id)} checks={data.checks.filter(check => check.owner_type === 'stack' && check.owner_id === selectedStack.id)} httpCollections={(data.http_collections ?? []).filter(item => item.stack_id === selectedStack.id)} api={api} close={() => { setSelectedStackID(''); setEditStackID(''); setCheckReturnID('') }} back={checkBack} openGraph={() => openStackGraph(selectedStack.id)} openMember={id => { const parentID = selectedStack.id; setSelectedStackID(''); setEditStackID(''); openCommand(id, parentID) }} openHTTP={() => { setSelectedStackID(''); setEditStackID(''); setPage('http') }} action={(action, commandIDs, environment) => stackAction(selectedStack, action, commandIDs, environment)} memberAction={(command, action) => commandAction(command, action)} runCheck={checkAction} save={input => { saveStack(selectedStack, input); setEditStackID('') }} remove={() => setDeleteTarget({ type: 'stack', item: selectedStack })} busy={busy === selectedStack.id} globalBusy={busy} accepting={accepting} refresh={reload} initialEditing={editStackID === selectedStack.id} />}
    {promoteRun && api && <PromoteDialog run={promoteRun} projects={data.projects} collections={data.collections} close={() => setPromoteRun(null)} submit={savePromotion} createProject={createProjectForPromotion} createCollection={createCollectionForPromotion} busy={busy === `promote-${promoteRun.id}`} />}
    {collectionOpen && <CollectionDialog project={data.projects.find(item => item.id === workspaceID)} close={() => setCollectionOpen(false)} submit={createCollection} busy={busy === 'create-collection'} />}
	{stackOpen && <StackDialog commands={data.commands} projects={data.projects} collections={data.collections} selectedProject={workspaceID ?? undefined} close={() => setStackOpen(false)} submit={createStack} busy={busy === 'create-stack'} />}
    {promotionReceipt && <PromotionReceipt result={promotionReceipt} project={data.projects.find(item => item.id === promotionReceipt.command.project_id)} onView={() => { if (promotionReceipt.command.project_id) setWorkspace(promotionReceipt.command.project_id, 'services'); setPromotionReceipt(null) }} close={() => setPromotionReceipt(null)} />}
    {workspaceCreateOpen && <WorkspaceCreateDialog close={() => setWorkspaceCreateOpen(false)} submit={createWorkspace} busy={busy === 'create-workspace'} />}
    {workspaceManageOpen && <WorkspaceManageDialog data={data} selectedID={workspaceID} onSelect={id => setWorkspace(id)} onNew={() => { setWorkspaceManageOpen(false); setWorkspaceCreateOpen(true) }} close={() => setWorkspaceManageOpen(false)} />}
	{shutdownOpen && api && <ShutdownDialog data={data} close={() => setShutdownOpen(false)} confirm={shutdown} busy={busy === 'runtime-shutdown'} mode={api.mode} />}
	{deleteTarget && <DeleteSavedDialog target={deleteTarget} close={() => setDeleteTarget(null)} confirm={deleteSaved} busy={busy === deleteTarget.item.id} />}
	{keepStopTarget && <KeepStopDialog command={keepStopTarget} close={() => setKeepStopTarget(null)} confirm={confirmKeepStop} />}
	{composeOpen && api && <ComposeImportDialog api={api} projects={data.projects} collections={data.collections} selectedProject={workspaceID ?? undefined} close={() => setComposeOpen(false)} created={() => { setComposeOpen(false); void reload() }} />}
    {parameterRequest && <ParameterDialog request={parameterRequest} close={() => setParameterRequest(null)} />}
    {worktreeCommand && api && <WorktreeStartDialog command={worktreeCommand} commands={data.commands} runs={data.runs} api={api} close={() => setWorktreeCommandID('')} started={() => void reload()} failed={setLateError} />}
	<ShortcutsDialog search={api ? (text, signal) => api.search(text, signal) : undefined} onHit={openHit} finds={finds} onNewAgent={() => setNewChat({})} open={shortcutsOpen} onOpen={setShortcutsOpen} onTheme={() => setTheme(current => current === 'light' ? 'dark' : 'light')} pages={[...NAV_GROUPS.flatMap(group => group.links.map(([id, label]) => ({ label, open: () => setPage(id) }))), { label: 'Pazar yeri', open: () => openMarketplace('') }, { label: 'Ayarlar', open: () => setPage('settings') }]} />
	{gateRequest && <StackGateDialog request={gateRequest} close={() => setGateRequest(null)} />}
	{prereqRequest && <StackPrerequisitesDialog request={prereqRequest} close={() => setPrereqRequest(null)} />}
  </div></ConnectorPageContext.Provider></FavoritesProvider></AsksProvider>
}
