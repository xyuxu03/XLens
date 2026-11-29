declare namespace Api {
  /**
   * namespace MCP
   *
   * backend api module: "mcp" (console-issued agent credentials + service
   * on/off switch; admin only)
   */
  namespace MCP {
    /** GET /mcp/config */
    interface Config {
      enabled: boolean;
      /** six-tool AI-first endpoint */
      mcp_path: string;
      /** full power-user endpoint */
      advanced_path?: string;
      token_store: boolean;
      master_token: boolean;
    }

    /** POST /mcp/config */
    interface SetEnabledResult {
      success: boolean;
      enabled: boolean;
    }

    interface ToolPolicy {
      name: string;
      description: string;
      read_only: boolean;
      mutating: boolean;
      default_enabled: boolean;
      enabled: boolean;
    }

    interface PolicyConfig {
      enabled: boolean;
      persistent: boolean;
      tools: ToolPolicy[];
    }

    /** one issued token row (GET /mcp/tokens — never the plaintext) */
    interface TokenRow {
      id: string;
      name: string;
      created_at: string;
      last_used_at?: string | null;
      allowed_tools?: string[];
      expires_at?: string;
      disabled: boolean;
    }

    /** POST /mcp/token — plaintext shown exactly once */
    interface TokenCreated {
      success: boolean;
      name: string;
      token: string;
      url: string;
      opencode_config: string;
      hint?: string;
    }
  }
}