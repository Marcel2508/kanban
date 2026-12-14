// Inline stroke icons (16×16 grid, currentColor). Keep them small and consistent.

import type { ReactNode } from 'react'

const I = ({ children, size = 16 }: { children: ReactNode; size?: number }) => (
  <svg viewBox="0 0 16 16" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden>{children}</svg>
)
export const IconX = () => <I><path d="M4 4l8 8M12 4l-8 8" /></I>
export const IconPlus = () => <I><path d="M8 3v10M3 8h10" /></I>
export const IconBoard = () => <I><rect x="2" y="2.5" width="3.5" height="11" rx="1" /><rect x="6.75" y="2.5" width="3.5" height="7.5" rx="1" /><rect x="11.5" y="2.5" width="2.5" height="5" rx="1" /></I>
export const IconList = () => <I><path d="M5.5 4h8M5.5 8h8M5.5 12h8" /><circle cx="2.75" cy="4" r=".6" fill="currentColor" /><circle cx="2.75" cy="8" r=".6" fill="currentColor" /><circle cx="2.75" cy="12" r=".6" fill="currentColor" /></I>
export const IconGear = () => <I><circle cx="8" cy="8" r="2.2" /><path d="M8 1.5v1.8M8 12.7v1.8M14.5 8h-1.8M3.3 8H1.5M12.6 3.4l-1.3 1.3M4.7 11.3l-1.3 1.3M12.6 12.6l-1.3-1.3M4.7 4.7L3.4 3.4" /></I>
export const IconShield = () => <I><path d="M8 1.8l5 2v4c0 3.2-2.2 5.3-5 6.4-2.8-1.1-5-3.2-5-6.4v-4z" /></I>
export const IconUser = () => <I><circle cx="8" cy="5.5" r="2.7" /><path d="M2.8 14c.6-2.8 2.7-4.3 5.2-4.3s4.6 1.5 5.2 4.3" /></I>
export const IconLogout = () => <I><path d="M6 2.5H3.5v11H6M10 5l3 3-3 3M13 8H6" /></I>
export const IconComment = () => <I size={14}><path d="M2.5 3.5h11v7h-6l-3 2.5v-2.5h-2z" /></I>
export const IconClip = () => <I size={14}><path d="M10.5 5L6 9.5a1.4 1.4 0 002 2L13 6.5a2.8 2.8 0 00-4-4L4 7.5a4.2 4.2 0 006 6l4-4" /></I>
export const IconSub = () => <I size={14}><path d="M4 2.5v7.5h7M8.5 7.5L11 10l-2.5 2.5" /></I>
export const IconChevron = () => <I size={14}><path d="M4 6l4 4 4-4" /></I>
/** Eye-slash: hidden (no access, hidden by hand). */
export const IconEyeOff = ({ size = 16 }: { size?: number }) => (
  <I size={size}>
    <path d="M2 2l12 12" />
    <path d="M6.6 3.6A6.6 6.6 0 0115 8a8.4 8.4 0 01-1.9 2.4M11 12a6.3 6.3 0 01-3 .7C4.5 12.7 2 10.4 1 8a8 8 0 012.6-3.3" />
    <path d="M6.6 6.6a2 2 0 002.8 2.8" />
  </I>
)
export const IconEye = () => <I><path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" /><circle cx="8" cy="8" r="2" /></I>
export const IconLink = () => <I><path d="M6.5 9.5l3-3M7 4.5l1-1a2.8 2.8 0 014 4l-1 1M9 11.5l-1 1a2.8 2.8 0 01-4-4l1-1" /></I>
export const IconMaximize = () => <I><path d="M9.5 2.5h4v4M13.5 2.5l-4.5 4.5M6.5 13.5h-4v-4M2.5 13.5L7 9" /></I>
export const IconMinimize = () => <I><path d="M13.5 2.5L9.5 6.5M9.5 3v3.5H13M2.5 13.5l4-4M3 9.5h3.5V13" /></I>
export const IconPencil = () => <I><path d="M10.5 2.5l3 3-8 8h-3v-3zM9 4l3 3" /></I>
export const IconTrash = () => <I><path d="M2.5 4.5h11M6 4.5V3h4v1.5M4 4.5l.7 9h6.6l.7-9" /></I>
export const IconSearch = () => <I><circle cx="7" cy="7" r="4.5" /><path d="M10.5 10.5l3 3" /></I>
export const IconGrip = () => <I><circle cx="6" cy="4" r=".8" fill="currentColor" /><circle cx="10" cy="4" r=".8" fill="currentColor" /><circle cx="6" cy="8" r=".8" fill="currentColor" /><circle cx="10" cy="8" r=".8" fill="currentColor" /><circle cx="6" cy="12" r=".8" fill="currentColor" /><circle cx="10" cy="12" r=".8" fill="currentColor" /></I>
export const IconDots = () => <I><circle cx="3.5" cy="8" r=".9" fill="currentColor" /><circle cx="8" cy="8" r=".9" fill="currentColor" /><circle cx="12.5" cy="8" r=".9" fill="currentColor" /></I>
export const IconFile = () => <I><path d="M4 1.5h5l3 3v10H4z" /><path d="M9 1.5v3h3" /></I>
export const IconMenu = () => <I><path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" /></I>
export const IconKeyboard = () => <I><rect x="1.5" y="4" width="13" height="8.5" rx="1.5" /><path d="M4 7h.01M6.5 7h.01M9 7h.01M11.5 7h.01M5 10h6" /></I>
export const IconCalendar = () => <I size={14}><rect x="2" y="3" width="12" height="11" rx="1.5" /><path d="M2 6.5h12M5.5 1.5v3M10.5 1.5v3" /></I>
export const IconInbox = ({ size = 28 }: { size?: number }) => <I size={size}><path d="M2 9.5l1.8-6h8.4l1.8 6v4H2z" /><path d="M2 9.5h3.5l1 1.5h3l1-1.5H14" /></I>
export const IconTarget = () => <I size={14}><circle cx="8" cy="8" r="6" /><circle cx="8" cy="8" r="2.5" /></I>
export const IconChevronDown = () => <I size={12}><path d="M4 6l4 4 4-4" /></I>
export const IconTag = () => <I size={13}><path d="M2 2.5h5.5L14 9l-5 5-6.5-6.5z" /><circle cx="5.2" cy="5.7" r=".9" fill="currentColor" /></I>
export const IconKey = () => <I><circle cx="5" cy="11" r="3" /><path d="M7.2 8.8L13.5 2.5M11 5l1.8 1.8M9.5 6.5l1.3 1.3" /></I>
export const IconArrowUp = () => <I size={14}><path d="M8 13V3.5M4 7.5l4-4 4 4" /></I>
export const IconCopy = () => <I size={14}><rect x="5" y="5" width="9" height="9" rx="1.5" /><path d="M11 5V3.5A1.5 1.5 0 009.5 2h-6A1.5 1.5 0 002 3.5v6A1.5 1.5 0 003.5 11H5" /></I>
export const IconGauge = () => <I size={13}><path d="M2.5 11a5.5 5.5 0 1111 0" /><path d="M8 11l2.5-3.5" /></I>
export const IconFilter = () => <I size={14}><path d="M2 3.5h12l-4.5 5.2v4.3l-3-1.5V8.7z" /></I>
export const IconChevronLeft = ({ size = 16 }: { size?: number }) => <I size={size}><path d="M10 3.5L5.5 8l4.5 4.5" /></I>
export const IconChevronRight = ({ size = 16 }: { size?: number }) => <I size={size}><path d="M6 3.5L10.5 8 6 12.5" /></I>
export const IconDownload = () => <I><path d="M8 2.5v8M4.5 7L8 10.5 11.5 7M3 13.5h10" /></I>
export const IconExternal = () => <I><path d="M9.5 2.5h4v4M13.5 2.5L7.5 8.5M11.5 9.5v4h-9v-9h4" /></I>
export const IconSun = () => <I size={15}><circle cx="8" cy="8" r="2.8" /><path d="M8 1.5v1.3M8 13.2v1.3M1.5 8h1.3M13.2 8h1.3M3.4 3.4l.9.9M11.7 11.7l.9.9M3.4 12.6l.9-.9M11.7 4.3l.9-.9" /></I>
export const IconMoon = () => <I size={15}><path d="M13.2 9.6A5.6 5.6 0 016.4 2.8a5.6 5.6 0 106.8 6.8z" /></I>
export const IconMonitor = () => <I size={15}><rect x="1.8" y="2.5" width="12.4" height="8.5" rx="1.3" /><path d="M5.5 13.8h5M8 11v2.8" /></I>
