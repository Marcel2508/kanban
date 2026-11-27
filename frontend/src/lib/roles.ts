import type { Role } from '../api'

/** Project roles from most to least privileged. */
export const ROLES: Role[] = ['owner', 'member', 'viewer']

export const canEditRole = (role: Role) => role !== 'viewer'
export const canManageRole = (role: Role) => role === 'owner'
