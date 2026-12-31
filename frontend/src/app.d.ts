// See https://svelte.dev/docs/kit/types#app.d.ts
// for information about these interfaces
declare global {
  namespace App {
    // interface Error {}
    // interface Locals {}
    // interface PageData {}
    // interface PageState {}
    // interface Platform {}
  }

  interface Window {
    __SKIP_AUTH__?: boolean;
    __graphCanvas?: {
      getSimulationNodes: () => {
        id: string;
        title: string;
        type?: string;
        x?: number;
        y?: number;
      }[];
      getSimulationLinks?: () => {
        id?: string;
        source: string;
        target: string;
        link_type?: string;
        weight?: number;
        source_type?: string;
      }[];
      transform: { x: number; y: number; k: number };
      getBlackHole?: () => { x: number; y: number; radius: number } | undefined;
      stopSimulation?: () => void;
      isStable?: () => boolean;
      isRevealing?: () => boolean;
      isSimulationRunning?: () => boolean;
      simulationAlpha?: () => number;
      getCaptionProbes?: () => {
        id: string;
        text: string;
        priority: number;
        opacity: number;
        preferredBox: [number, number, number, number] | null;
        finalBox: [number, number, number, number] | null;
        placement: "right" | "left" | "skipped" | "unmeasured";
      }[];
    };
  }

  interface Navigator {
    deviceMemory?: number;
  }

  var anomalyConfig: { reality_rift?: { core_color: string; glow_color: string } } | undefined;

  interface ImportMeta {
    readonly env: ImportMetaEnv;
  }

  interface ImportMetaEnv {
    readonly VITE_API_URL?: string;
    readonly VITE_GRAPH_SERVICE_URL?: string;
  }
}

export {};
