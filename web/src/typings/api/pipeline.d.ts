declare namespace Api {
  /**
   * namespace Pipeline — 自定义 Pipeline 编排（ADR 0010）
   *
   * backend api module: "pipelines/custom" + "pipelines/validate" + "converters"
   */
  namespace Pipeline {
    /** 输入边 */
    interface InputEdge {
      from: string;
      convert?: string;
      feedback?: boolean;
    }

    interface FeedbackPolicy {
      enabled: boolean;
      max_rounds?: number;
      budget?: number;
    }

    interface ExecutionOverride {
      concurrency?: number;
      qps?: number;
      pps?: number;
      timeout?: string;
      retry?: number;
      batch_size?: number;
    }

    /** 单个 stage 的 spec */
    interface StageSpec {
      name: string;
      capability: string;
      inputs: InputEdge[];
      optional?: boolean;
      on_failure?: 'abort' | 'continue';
      batch?: number;
      feedback?: FeedbackPolicy;
      options?: Record<string, unknown>;
      execution?: ExecutionOverride;
    }

    interface Parameter {
      name: string;
      type: 'string' | 'number' | 'bool';
      default?: unknown;
      min?: number;
      max?: number;
    }

    /** pipeline spec 文档 */
    interface Spec {
      schema_version?: number;
      name: string;
      title?: string;
      description?: string;
      parameters?: Parameter[];
      vars?: Record<string, unknown>;
      stages: StageSpec[];
    }

    /** 编译产物模板 */
    interface Template {
      name: string;
      title?: string;
      description?: string;
      stages: StageSpec[];
    }

    interface Diagnostic {
      severity: string;
      code: string;
      stage?: string;
      field?: string;
      message: string;
      candidates?: string[];
    }

    interface CompileResult {
      template: Template;
      diagnostics: Diagnostic[] | null;
    }

    /** 持久化的 pipeline */
    interface Pipeline {
      id: string;
      seq: number;
      name: string;
      title?: string;
      description?: string;
      scope: string;
      project_id?: string;
      spec: Spec;
      schema_version: number;
      version: number;
      created_by?: string;
      created_at: string;
      updated_at: string;
    }

    /** pipeline + 编译结果 */
    interface Detail {
      pipeline: Pipeline;
      compiled: CompileResult;
    }

    interface ConverterInfo {
      name: string;
      from: string;
      to: string;
    }

    interface ConvertersResponse {
      converters: ConverterInfo[];
    }

    /** create/update payload */
    interface Request {
      name?: string;
      title?: string;
      description?: string;
      scope?: string;
      project_id?: string;
      spec: Spec;
    }
  }
}
