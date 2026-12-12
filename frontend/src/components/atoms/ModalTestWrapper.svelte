<script lang="ts">
  import Modal from "$components/atoms/Modal.svelte";

  interface Props {
    open: boolean;
    title: string;
    onClose?: () => void;
    content?: string;
  }

  const { open, title, onClose, content }: Props = $props();
</script>

<Modal {open} {title} {onClose}>
  {content}
</Modal>
