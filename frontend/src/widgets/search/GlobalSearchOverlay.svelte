<script lang="ts">
  import { browser } from "$app/env";
  import SearchBar from "./SearchBar.svelte";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import { isEditableKeyboardTarget } from "$shared/utils/editable-target";

  const locale = getCurrentLocale();
  const t = (key: string) => formatMessage(key, locale);

  interface Props {
    onClose: () => void;
  }

  const { onClose }: Props = $props();

  const previouslyFocused =
    browser && document.activeElement instanceof HTMLElement ? document.activeElement : null;

  function close() {
    onClose();
    queueMicrotask(() => {
      if (previouslyFocused?.isConnected) {
        previouslyFocused.focus();
      }
    });
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (event.key !== "Escape") return;
    const keyboardTarget = event.target instanceof Element ? event.target : document.activeElement;
    const ownSearchInput =
      keyboardTarget instanceof Element &&
      keyboardTarget.closest(
        '[data-testid="global-search-overlay"] [data-testid="search-input"]'
      ) !== null;
    if (isEditableKeyboardTarget(event) && !ownSearchInput) return;
    event.preventDefault();
    close();
  }
</script>

<svelte:window onkeydown={handleKeyDown} />

<div class="global-search-backdrop" data-testid="global-search-overlay">
  <div
    class="global-search-dialog"
    role="dialog"
    aria-modal="true"
    aria-labelledby="global-search-title"
  >
    <div class="global-search-header">
      <h2 id="global-search-title">{t("search.title")}</h2>
      <button
        type="button"
        class="global-search-close"
        onclick={close}
        aria-label={t("common.close")}
        data-testid="global-search-close"
      >
        ×
      </button>
    </div>
    <SearchBar placeholder={t("search.pagePlaceholder")} autoFocus={true} navigateOnInput={false} />
  </div>
</div>

<style>
  .global-search-backdrop {
    position: fixed;
    inset: 0;
    z-index: 220;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 12vh 1rem 1rem;
    background: rgba(0, 0, 0, 0.58);
    backdrop-filter: blur(4px);
    box-sizing: border-box;
  }

  .global-search-dialog {
    width: min(680px, 100%);
    padding: 1rem;
    border: 1px solid rgba(34, 211, 238, 0.28);
    border-radius: 0.9rem;
    background: var(--carbon-black, #050508);
    box-shadow: 0 24px 80px rgba(0, 0, 0, 0.55);
  }

  .global-search-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    margin-bottom: 0.85rem;
  }

  h2 {
    margin: 0;
    color: var(--carbon-text, #f0f0f5);
    font-size: 1.05rem;
  }

  .global-search-close {
    width: 2rem;
    height: 2rem;
    border: 0;
    border-radius: 0.45rem;
    background: transparent;
    color: var(--carbon-text, #f0f0f5);
    font-size: 1.35rem;
    cursor: pointer;
  }

  .global-search-close:hover,
  .global-search-close:focus-visible {
    background: rgba(255, 255, 255, 0.1);
    outline: none;
  }
</style>
