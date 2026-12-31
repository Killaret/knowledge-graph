<script lang="ts">
  import StateIllustration from "./StateIllustration.svelte";
  import type { ErrorResponse } from "$shared/types/errors";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  type IllustrationType =
    "empty" | "error" | "404" | "offline" | "no-links" | "no-results" | "server-error";

  interface Props {
    error: ErrorResponse | null;
    onClose?: () => void;
    illustrationType?: IllustrationType;
  }

  const { error, onClose, illustrationType }: Props = $props();

  const errorIllustrationMap: Record<string, IllustrationType> = {
    NOT_FOUND: "404",
    VALIDATION_ERROR: "error",
    INTERNAL_ERROR: "server-error",
    CONFLICT: "error",
  };

  const resolvedIllustrationType = $derived(
    illustrationType ?? (error ? errorIllustrationMap[error.code] : undefined)
  );

  function handleClose() {
    onClose?.();
  }

  const codeToMessageKey: Record<string, string> = {
    AUTH_ERROR: "auth.invalidCredentials",
    REGISTER_ERROR: "auth.registrationFailed",
    RESET_PASSWORD_ERROR: "auth.resetPasswordFailed",
    FORGOT_PASSWORD_ERROR: "auth.forgotPasswordFailed",
    VALIDATION_ERROR: "error.validationFailed",
    INVALID_REQUEST: "error.invalidRequest",
    INVALID_UUID: "error.invalidRequest",
    NOT_FOUND: "error.notFound",
    UNAUTHORIZED: "error.unauthorized",
    FORBIDDEN: "error.forbidden",
    CONFLICT: "error.conflict",
    INTERNAL_ERROR: "error.serverError",
    NETWORK_ERROR: "error.networkError",
    DUPLICATE_LINK: "error.duplicateLink",
    connection_exists: "error.duplicateLink",
  };

  const displayMessage = $derived.by(() => {
    if (!error) return null;
    if (error.userMessage) return error.userMessage;
    return t(codeToMessageKey[error.code] ?? "error.generic");
  });
</script>

{#if error}
  <div class="error-container" role="alert" aria-live="assertive">
    <button
      class="close-button"
      onclick={handleClose}
      aria-label={t("error.closeAria")}
      type="button"
    >
      ×
    </button>

    {#if resolvedIllustrationType}
      <div class="error-illustration">
        <StateIllustration type={resolvedIllustrationType} />
      </div>
    {/if}

    <div class="error-header">
      <span class="error-icon" aria-hidden="true">⚠️</span>
      <span class="error-title">{t("error.title")}</span>
    </div>

    <p class="error-message">{displayMessage}</p>

    {#if error.details && error.details.length > 0}
      <div class="error-details">
        <p class="details-title">{t("error.detailsTitle")}</p>
        <ul class="details-list">
          {#each error.details as detail}
            <li class="detail-item">
              <span class="detail-field">{detail.field}</span>
              <span class="detail-separator">—</span>
              <span class="detail-reason">{detail.message}</span>
              {#if detail.received !== undefined}
                <span class="detail-received">
                  {t("error.received", {
                    value: JSON.stringify(detail.received),
                  })}
                </span>
              {/if}
            </li>
          {/each}
        </ul>
      </div>
    {/if}

    <details class="error-technical-details">
      <summary>{t("error.technicalDetails")}</summary>
      <dl class="technical-details-list">
        <div class="technical-details-row">
          <dt>{t("error.technicalCode")}</dt>
          <dd>{error.code}</dd>
        </div>
        {#if error.message && error.message !== error.userMessage}
          <div class="technical-details-row">
            <dt>{t("error.serverMessage")}</dt>
            <dd>{error.message}</dd>
          </div>
        {/if}
      </dl>
    </details>
  </div>
{/if}

<style>
  .error-container {
    position: relative;
    padding: 1rem 1.25rem;
    margin: 0.5rem 0;
    background: var(--color-surface, #1e293b);
    border-left: 4px solid var(--color-danger, #ef4444);
    border-radius: 0 8px 8px 0;
    box-shadow:
      0 4px 6px -1px rgba(0, 0, 0, 0.1),
      0 2px 4px -1px rgba(0, 0, 0, 0.06);
    color: var(--color-text, #f1f5f9);
  }

  .close-button {
    position: absolute;
    top: 0.5rem;
    right: 0.5rem;
    background: none;
    border: none;
    font-size: 1.5rem;
    line-height: 1;
    color: var(--color-text-muted, #94a3b8);
    cursor: pointer;
    padding: 0.25rem 0.5rem;
    border-radius: 4px;
    transition:
      color 0.2s,
      background-color 0.2s;
  }

  .close-button:hover {
    color: var(--color-text, #f1f5f9);
    background-color: rgba(255, 255, 255, 0.1);
  }

  .close-button:focus {
    outline: 2px solid var(--color-danger, #ef4444);
    outline-offset: 2px;
  }

  .error-header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 0.5rem;
    padding-right: 2rem;
  }

  .error-icon {
    font-size: 1.25rem;
    flex-shrink: 0;
  }

  .error-title {
    font-weight: 600;
    font-size: 1rem;
    color: var(--color-danger, #ef4444);
    letter-spacing: 0.02em;
  }

  .error-message {
    margin: 0 0 0.75rem 0;
    font-size: 0.95rem;
    line-height: 1.5;
    color: var(--color-text, #f1f5f9);
    padding-right: 2rem;
  }

  .error-details {
    margin-top: 0.75rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border, rgba(255, 255, 255, 0.1));
  }

  .error-illustration {
    display: flex;
    justify-content: center;
    margin-bottom: 1rem;
  }

  .error-technical-details {
    margin-top: 0.75rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border, rgba(255, 255, 255, 0.1));
    font-size: 0.8rem;
    color: var(--color-text-muted, #94a3b8);
  }

  .error-technical-details summary {
    cursor: pointer;
    user-select: none;
  }

  .technical-details-list {
    margin: 0.5rem 0 0;
  }

  .technical-details-row {
    display: grid;
    grid-template-columns: minmax(6rem, max-content) 1fr;
    gap: 0.5rem;
    margin-top: 0.25rem;
  }

  .technical-details-row dt {
    font-weight: 600;
  }

  .technical-details-row dd {
    margin: 0;
    overflow-wrap: anywhere;
    font-family: monospace;
  }

  .details-title {
    margin: 0 0 0.5rem 0;
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--color-text-muted, #94a3b8);
  }

  .details-list {
    margin: 0;
    padding-left: 1.25rem;
    list-style-type: disc;
  }

  .detail-item {
    margin-bottom: 0.375rem;
    font-size: 0.875rem;
    line-height: 1.4;
  }

  .detail-field {
    font-weight: 600;
    color: var(--color-danger-light, #f87171);
  }

  .detail-separator {
    margin: 0 0.25rem;
    color: var(--color-text-muted, #94a3b8);
  }

  .detail-reason {
    color: var(--color-text, #f1f5f9);
  }

  .detail-received {
    display: block;
    margin-top: 0.125rem;
    font-size: 0.8rem;
    color: var(--color-text-muted, #94a3b8);
    font-family: monospace;
  }
</style>
