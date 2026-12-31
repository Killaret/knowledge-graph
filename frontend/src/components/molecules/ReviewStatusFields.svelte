<script lang="ts">
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";

  type ReviewDecision = "leave" | "verify" | "reject";

  interface Props {
    status?: "needs_review" | "unavailable" | null;
    decision?: ReviewDecision;
    disabled?: boolean;
    name?: string;
    testIdPrefix?: string;
  }

  /* eslint-disable prefer-const -- Svelte 5 bindable props require let */
  let {
    status = null,
    decision = $bindable<ReviewDecision>("leave"),
    disabled = false,
    name = "content-review-decision",
    testIdPrefix = "review-status",
  }: Props = $props();

  const locale = getCurrentLocale();
  const t = (key: string) => formatMessage(key, locale);
</script>

{#if status === "needs_review" || status === "unavailable"}
  <fieldset class="review-status" data-testid={`${testIdPrefix}-fields`}>
    <legend>{t("note.reviewQuestion")}</legend>
    <p class="review-hint" data-testid={`${testIdPrefix}-hint`}>{t("note.reviewHint")}</p>

    <label class="review-option">
      <input
        type="radio"
        {name}
        value="leave"
        bind:group={decision}
        {disabled}
        data-testid={`${testIdPrefix}-leave`}
      />
      <span>{t("note.reviewLeave")}</span>
    </label>

    <label class="review-option">
      <input
        type="radio"
        {name}
        value="verify"
        bind:group={decision}
        {disabled}
        data-testid={`${testIdPrefix}-verify`}
      />
      <span>{t("note.reviewVerify")}</span>
    </label>

    <label class="review-option">
      <input
        type="radio"
        {name}
        value="reject"
        bind:group={decision}
        {disabled}
        data-testid={`${testIdPrefix}-reject`}
      />
      <span>{t("note.reviewReject")}</span>
    </label>
  </fieldset>
{/if}

<style>
  .review-status {
    margin: 0 0 1rem;
    padding: 0.875rem;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 10px;
    background: color-mix(in srgb, var(--carbon-glow-cyan, #22d3ee) 5%, transparent);
  }

  legend {
    padding: 0 0.35rem;
    font-weight: 600;
    color: var(--carbon-text, #f0f0f5);
    font-size: 0.9rem;
  }

  .review-hint {
    margin: 0 0 0.75rem;
    color: var(--carbon-text-muted, #8b8b9e);
    font-size: 0.8125rem;
    line-height: 1.4;
  }

  .review-option {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    margin: 0.45rem 0;
    color: var(--carbon-text, #f0f0f5);
    font-size: 0.875rem;
    line-height: 1.35;
  }

  .review-option input {
    width: auto;
    margin-top: 0.15rem;
    accent-color: var(--carbon-glow-cyan, #22d3ee);
  }
</style>
