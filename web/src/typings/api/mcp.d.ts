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
      mcp_path: string;
      token_store: boolean;
      master_token: boolean;
    }

    /** POST /mcp/config */
    interface SetEnabledResult {
      success: boolean;
      enabled: boolean;
    }

    /** one issued token row (GET /mcp/tokens — never the plaintext) */
    interface TokenRow {
      id: string;
      name: string;
      created_at: string;
      last_used_at?: string | null;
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