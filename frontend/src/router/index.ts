/**
 * Vue Router configuration with authentication and role-based navigation guards.
 */
import {
  createRouter,
  createWebHistory,
  type Router,
  type RouterHistory,
  type RouteRecordRaw,
} from 'vue-router'
import type { UserRole } from '@/api/types'
import { useAuthStore } from '@/stores/auth'

declare module 'vue-router' {
  interface RouteMeta {
    requiresAuth?: boolean
    guestOnly?: boolean
    role?: UserRole
  }
}

export const routes: RouteRecordRaw[] = [
  {
    path: '/',
    redirect: '/dashboard',
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { guestOnly: true },
  },
  {
    path: '/dashboard',
    name: 'dashboard',
    component: () => import('@/views/DashboardView.vue'),
    meta: { requiresAuth: true, role: 'customer' },
  },
  {
    path: '/beneficiaries',
    name: 'beneficiaries',
    component: () => import('@/views/BeneficiariesView.vue'),
    meta: { requiresAuth: true, role: 'customer' },
  },
  {
    path: '/send',
    name: 'send',
    component: () => import('@/views/SendMoneyView.vue'),
    meta: { requiresAuth: true, role: 'customer' },
  },
  {
    path: '/history',
    name: 'history',
    component: () => import('@/views/HistoryView.vue'),
    meta: { requiresAuth: true, role: 'customer' },
  },
  {
    path: '/staff',
    redirect: '/staff/transactions',
  },
  {
    path: '/staff/transactions',
    name: 'staff-transactions',
    component: () => import('@/views/StaffTransactionsView.vue'),
    meta: { requiresAuth: true, role: 'staff' },
  },
  {
    path: '/:pathMatch(.*)*',
    redirect: '/dashboard',
  },
]

function homeForRole(role: UserRole | undefined): string {
  return role === 'staff' ? '/staff/transactions' : '/dashboard'
}

/**
 * Creates a Router instance wired with auth and role guards.
 * Accepting a custom history lets unit tests use createMemoryHistory cleanly.
 */
export function createAppRouter(
  history: RouterHistory = createWebHistory(import.meta.env.BASE_URL),
): Router {
  const router = createRouter({
    history,
    routes,
  })

  router.beforeEach((to) => {
    const auth = useAuthStore()

    if (to.meta.requiresAuth && !auth.isAuthenticated) {
      return { path: '/login' }
    }

    if (to.meta.guestOnly && auth.isAuthenticated) {
      return { path: homeForRole(auth.user?.role) }
    }

    if (to.meta.role && auth.user?.role !== to.meta.role) {
      return { path: homeForRole(auth.user?.role) }
    }

    return true
  })

  return router
}

const router = createAppRouter()

export default router
