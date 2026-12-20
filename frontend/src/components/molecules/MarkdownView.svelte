<script lang="ts">
  import { parseMarkdown, type MarkdownInline } from "$shared/utils/markdown";

  // Renders note Markdown as readable article markup. No {@html} anywhere:
  // Svelte escapes every string, so note content can never execute markup.
  // What the parser does not recognize degrades to the original plain text.

  const { source }: { source: string } = $props();

  const blocks = $derived(parseMarkdown(source ?? ""));

  function isExternal(href: string): boolean {
    return href.startsWith("http://") || href.startsWith("https://");
  }
</script>

{#snippet renderInlines(inlines: MarkdownInline[])}
  {#each inlines as inline, index (index)}
    {#if inline.kind === "text"}
      {inline.text}
    {:else if inline.kind === "bold"}
      <strong>{@render renderInlines(inline.children)}</strong>
    {:else if inline.kind === "italic"}
      <em>{@render renderInlines(inline.children)}</em>
    {:else if inline.kind === "code"}
      <code class="md-inline-code">{inline.text}</code>
    {:else if inline.kind === "link"}
      <a
        href={inline.href}
        target={isExternal(inline.href) ? "_blank" : undefined}
        rel={isExternal(inline.href) ? "noopener noreferrer" : undefined}
      >
        {inline.text}
      </a>
    {/if}
  {/each}
{/snippet}

<div class="markdown-view" data-testid="markdown-view">
  {#each blocks as block, index (index)}
    {#if block.kind === "heading"}
      {#if block.level <= 2}
        <h2 class="md-heading">{@render renderInlines(block.inlines)}</h2>
      {:else if block.level === 3}
        <h3 class="md-heading">{@render renderInlines(block.inlines)}</h3>
      {:else if block.level === 4}
        <h4 class="md-heading">{@render renderInlines(block.inlines)}</h4>
      {:else if block.level === 5}
        <h5 class="md-heading">{@render renderInlines(block.inlines)}</h5>
      {:else}
        <h6 class="md-heading">{@render renderInlines(block.inlines)}</h6>
      {/if}
    {:else if block.kind === "paragraph"}
      <p class="md-paragraph">
        {#each block.inlines as inline, inlineIndex (inlineIndex)}
          {#if inline.kind === "text"}
            {#each inline.text.split("\n") as line, lineIndex (lineIndex)}
              {#if lineIndex > 0}<br />{/if}{line}
            {/each}
          {:else}
            {@render renderInlines([inline])}
          {/if}
        {/each}
      </p>
    {:else if block.kind === "code"}
      <pre class="md-code" data-lang={block.lang || undefined}><code>{block.text}</code></pre>
    {:else if block.kind === "list"}
      {#if block.ordered}
        <ol class="md-list">
          {#each block.items as item, itemIndex (itemIndex)}
            <li style="--md-depth: {item.depth}">{@render renderInlines(item.inlines)}</li>
          {/each}
        </ol>
      {:else}
        <ul class="md-list">
          {#each block.items as item, itemIndex (itemIndex)}
            <li style="--md-depth: {item.depth}">{@render renderInlines(item.inlines)}</li>
          {/each}
        </ul>
      {/if}
    {:else if block.kind === "table"}
      <div class="md-table-wrap">
        <table class="md-table">
          <thead>
            <tr>
              {#each block.header as cell, cellIndex (cellIndex)}
                <th>{@render renderInlines(cell)}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each block.rows as row, rowIndex (rowIndex)}
              <tr>
                {#each row as cell, cellIndex (cellIndex)}
                  <td>{@render renderInlines(cell)}</td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else if block.kind === "quote"}
      <blockquote class="md-quote">
        {#each block.lines as line, lineIndex (lineIndex)}
          <p>{@render renderInlines(line)}</p>
        {/each}
      </blockquote>
    {:else if block.kind === "hr"}
      <hr class="md-hr" />
    {/if}
  {/each}
</div>

<style>
  .markdown-view {
    white-space: normal;
    line-height: 1.75;
  }

  .md-heading {
    line-height: 1.3;
    margin: 1.4em 0 0.5em;
    color: var(--carbon-text, #f0f0f5);
  }

  .md-heading:first-child {
    margin-top: 0;
  }

  h2.md-heading {
    font-size: 1.45rem;
  }

  h3.md-heading {
    font-size: 1.25rem;
  }

  h4.md-heading,
  h5.md-heading,
  h6.md-heading {
    font-size: 1.05rem;
  }

  .md-paragraph {
    margin: 0.75em 0;
  }

  .md-code {
    background: var(--carbon-bg-secondary, rgba(255, 255, 255, 0.06));
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 6px;
    padding: 0.9em 1em;
    overflow-x: auto;
    font-size: 0.88em;
    line-height: 1.55;
  }

  .md-inline-code {
    background: var(--carbon-bg-secondary, rgba(255, 255, 255, 0.08));
    border-radius: 4px;
    padding: 0.1em 0.35em;
    font-size: 0.88em;
  }

  .md-list {
    margin: 0.6em 0;
    padding-left: 1.4em;
  }

  .md-list li {
    margin: 0.3em 0;
    margin-left: calc(var(--md-depth, 0) * 1.4em);
  }

  .md-table-wrap {
    overflow-x: auto;
    margin: 0.9em 0;
  }

  .md-table {
    border-collapse: collapse;
    font-size: 0.92em;
  }

  .md-table th,
  .md-table td {
    border: 1px solid var(--carbon-border, #2d2d3d);
    padding: 0.4em 0.7em;
    text-align: left;
  }

  .md-table th {
    background: var(--carbon-bg-secondary, rgba(255, 255, 255, 0.05));
  }

  .md-quote {
    margin: 0.9em 0;
    padding: 0.2em 0 0.2em 1em;
    border-left: 3px solid var(--carbon-border, #2d2d3d);
    color: var(--carbon-text-dim, #b8b8c8);
  }

  .md-quote p {
    margin: 0.35em 0;
  }

  .md-hr {
    border: none;
    border-top: 1px solid var(--carbon-border, #2d2d3d);
    margin: 1.4em 0;
  }

  .markdown-view a {
    color: var(--carbon-glow-cyan, #22d3ee);
    text-decoration: underline;
    text-underline-offset: 2px;
    overflow-wrap: anywhere;
  }
</style>
