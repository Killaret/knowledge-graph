<script lang="ts">
  import Button from "$components/atoms/Button.svelte";

  interface Props {
    variant?: "primary" | "secondary" | "danger" | "ghost";
    type?: "button" | "submit" | "reset";
    disabled?: boolean;
    onClick?: (e: MouseEvent) => void;
    dataTestid?: string;
    ariaLabel?: string;
    label: string;
  }

  const { variant, type, disabled, onClick, dataTestid, ariaLabel, label }: Props = $props();
</script>

<Button {variant} {type} {disabled} {onClick} data-testid={dataTestid} aria-label={ariaLabel}>
  {label}
</Button>
