<script lang="ts">
  import "$shared/styles/global.css";
  import ToastNotification from "$widgets/notification/ToastNotification.svelte";
  import GlobalSearchOverlay from "$widgets/search/GlobalSearchOverlay.svelte";
  import { shouldHandleGlobalSearchShortcut } from "$features/global-search/global-search-hotkey";
  import NotificationsCenter from "$widgets/notification/NotificationsCenter.svelte";
  import { page } from "$app/state";
  import { goto } from "$app/navigation";
  import { onMount } from "svelte";
  import {
    initAuth,
    isAuthenticated,
    isInitialized,
    isLoading,
    skipAuthMode,
  } from "$shared/stores/auth.svelte.js";
  import { startPreload } from "$shared/services/PreloadService";
  import {
    state as achievementsState,
    startPolling as startAchievementsPolling,
    stopPolling as stopAchievementsPolling,
    dismiss as dismissAchievement,
  } from "$entities/achievement/model/store.svelte.js";
  import { mode, getMessage } from "$shared/stores/lexicon-settings";
  import { Theme } from "$entities";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import {
    announceExclusiveOverlay,
    EXCLUSIVE_OVERLAY_EVENT,
    shouldCloseExclusiveOverlay,
  } from "$shared/utils/exclusive-overlay";
  import { isNoteDetailPath, isPublicRoute } from "$shared/utils/route-match";
  import {
    setInAppNotificationsArrivalHandler,
    startInAppNotificationsPolling,
    stopInAppNotificationsPolling,
  } from "$widgets/notification/in-app-notifications.svelte";

  const locale = getCurrentLocale();
  const t = (key: string) => formatMessage(key, locale);

  const { children } = $props();

  // Public routes that don't require authentication
  const publicRoutes = [
    "/", // Main page - accessible for guests
    "/graph", // Graph page - accessible for guests
    "/auth/login",
    "/auth/register",
    "/auth/forgot-password",
    "/auth/reset-password",
    "/auth/yandex/callback",
    "/health",
    "/test", // Test routes for visual regression testing
  ];

  // Toast notification state
  let toastMessage = $state("");
  let toastType: "success" | "error" | "info" | "warning" = $state("info");
  let showToast = $state(false);
  let toastGalacticMode = $state(false);

  // Check if we're in SKIP_AUTH mode
  let isSkipAuth = $state(false);
  let showGlobalSearch = $state(false);

  function handleGlobalSearchKeydown(event: KeyboardEvent) {
    if (!shouldHandleGlobalSearchShortcut(event)) return;
    event.preventDefault();

    if (page.url.pathname === "/search") {
      const input = document.querySelector<HTMLInputElement>('[data-testid="search-input"]');
      input?.focus();
      input?.select();
      return;
    }

    showGlobalSearch = true;
    announceExclusiveOverlay("global-search");
  }

  // Initialize auth once on mount
  onMount(() => {
    initAuth();
    const closeForOtherOverlay = (event: Event) => {
      if (shouldCloseExclusiveOverlay("global-search", event)) showGlobalSearch = false;
    };
    window.addEventListener("keydown", handleGlobalSearchKeydown);
    window.addEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
    return () => {
      window.removeEventListener("keydown", handleGlobalSearchKeydown);
      window.removeEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
    };
  });

  $effect(() => {
    if (page.url.pathname === "/search") {
      showGlobalSearch = false;
    }
  });

  // After hydration from localStorage, preload only for guests (avoids duplicate fetch + wrong UX)
  $effect(() => {
    if (isInitialized() && !isAuthenticated()) {
      startPreload();
    }
  });

  // Update isSkipAuth when initialized
  $effect(() => {
    if (isInitialized()) {
      isSkipAuth = skipAuthMode();
    }
  });

  // Route protection — wait for initAuth(); isLoading() is only for login/register actions, not bootstrap
  $effect(() => {
    const currentPath = page.url.pathname;

    if (
      isInitialized() &&
      !isLoading() &&
      !isPublicRoute(currentPath, publicRoutes) &&
      !isNoteDetailPath(currentPath) &&
      !isAuthenticated() &&
      !isSkipAuth
    ) {
      const returnUrl = encodeURIComponent(currentPath);
      goto(`/auth/login?redirect=${returnUrl}`);
    }
  });

  // Achievement polling
  $effect(() => {
    if (!isAuthenticated()) return;

    startAchievementsPolling();
    return () => {
      stopAchievementsPolling();
    };
  });

  // COMET-1: poll in-app reminders while the application is open. New unread
  // reminders arriving between polls surface as a toast through the arrival
  // handler (DEFECT-FIX-1 FB-04) — the list itself lives in NotificationsCenter.
  $effect(() => {
    if (!isAuthenticated()) return;

    setInAppNotificationsArrivalHandler((arrivals) => {
      const first = arrivals[0];
      if (!first) return;
      toastMessage = first.body ? `${first.title} — ${first.body}` : first.title;
      toastType = "info";
      showToast = true;
    });
    startInAppNotificationsPolling();
    return () => {
      setInAppNotificationsArrivalHandler(null);
      stopInAppNotificationsPolling();
    };
  });

  // Achievement notifications
  $effect(() => {
    const newAchievements = achievementsState.new;
    if (newAchievements.length > 0) {
      newAchievements.forEach((achievement) => {
        showAchievementNotification(achievement);
        dismissAchievement(achievement.id);
      });
    }
  });

  // Update galactic mode for toasts
  $effect(() => {
    let currentMode = "standard";
    mode.subscribe((m) => (currentMode = m))();
    toastGalacticMode = Theme.fromString(currentMode).isGalactic;
  });

  async function showAchievementNotification(achievement: { title: string }) {
    try {
      const msg = await getMessage("achievement", "unlocked", achievement.title);
      toastMessage = msg;
      toastType = "success";
      showToast = true;
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to get achievement message:", e);
      }
    }
  }

  function closeToast() {
    showToast = false;
  }
</script>

<div class="app-shell">
  {#if isSkipAuth}
    <div class="skip-auth-badge" title={t("layout.skipAuthTitle")}>SKIP_AUTH</div>
  {/if}

  <main class="app-main">
    {@render children()}
  </main>
</div>

{#if isAuthenticated()}
  <NotificationsCenter />
{/if}

{#if showGlobalSearch}
  <GlobalSearchOverlay onClose={() => (showGlobalSearch = false)} />
{/if}

{#if showToast}
  <ToastNotification
    message={toastMessage}
    type={toastType}
    useGalacticMode={toastGalacticMode}
    onClose={closeToast}
    duration={5000}
  />
{/if}

<style>
  .app-shell {
    display: flex;
    height: 100vh;
    overflow: hidden;
    position: relative;
  }

  .app-main {
    flex: 1;
    overflow-y: auto;
    min-width: 0; /* Prevent flexbox overflow issues */
    background: var(--gradient-cosmic-bg);
    color: var(--color-text-dark);
  }

  .skip-auth-badge {
    position: fixed;
    bottom: 10px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 9999;
    background: linear-gradient(135deg, #fbbf24 0%, #f59e0b 100%);
    color: #78350f;
    padding: 6px 12px;
    border-radius: 20px;
    font-size: 12px;
    font-weight: 600;
    box-shadow: 0 4px 12px rgba(251, 191, 36, 0.4);
    animation: pulse 2s ease-in-out infinite;
  }

  @keyframes pulse {
    0%,
    100% {
      opacity: 1;
      transform: scale(1);
    }
    50% {
      opacity: 0.8;
      transform: scale(1.05);
    }
  }
</style>
