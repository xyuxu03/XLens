/**
 * XLens backend api types.
 *
 * These files intentionally use a global `Api` namespace so the transport
 * layer can be migrated from the legacy Vue console without mechanically
 * rewriting every interface reference. tsconfig includes `src`, so all
 * declarations in this folder are part of the program.
 */
import './ai'
import './asset'
import './audit'
import './auth'
import './common'
import './dashboard'
import './endpoint'
import './event'
import './icp'
import './intel'
import './mcp'
import './meta'
import './notify'
import './observation'
import './pipeline'
import './policy'
import './project'
import './proxy'
import './rules'
import './scan'
import './schedule'
import './system'
import './target'
import './user'
