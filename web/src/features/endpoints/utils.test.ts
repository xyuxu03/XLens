import { describe, expect, it } from 'vitest'
import { buildEndpointCurl, methodTone, paramPreview } from './utils'

describe('methodTone', () => {
  it('maps HTTP methods to badge tones', () => {
    expect(methodTone('get')).toBe('success')
    expect(methodTone('POST')).toBe('warning')
    expect(methodTone('put')).toBe('info')
    expect(methodTone('patch')).toBe('info')
    expect(methodTone('delete')).toBe('neutral')
  })
})

describe('paramPreview', () => {
  it('renders in:name:type and caps the list', () => {
    expect(
      paramPreview(
        [
          { name: 'id', in: 'path', type: 'string' },
          { name: 'q', in: 'query' },
          { name: 'page' },
          { name: 'size' },
        ],
        2
      )
    ).toEqual(['path:id:string', 'query:q'])
    expect(paramPreview(undefined)).toEqual([])
  })
})

describe('buildEndpointCurl', () => {
  it('adds query params, auth header and JSON body', () => {
    const curl = buildEndpointCurl({
      method: 'post',
      url: 'http://example.com/api/users',
      auth_required: true,
      params: [
        { name: 'trace', in: 'query' },
        { name: 'name', in: 'body' },
      ],
    })

    expect(curl).toContain("curl -X POST 'http://example.com/api/users?trace='")
    expect(curl).toContain("-H 'Authorization: Bearer <token>'")
    expect(curl).toContain('-d \'{ "name": null }\'')
  })

  it('does not add a JSON body to GET', () => {
    const curl = buildEndpointCurl({
      method: 'GET',
      url: 'http://example.com/',
      auth_required: false,
      params: [{ name: 'id', in: 'body' }],
    })

    expect(curl).toBe("curl -X GET 'http://example.com/'")
  })

  it('appends query params with an existing query string', () => {
    const curl = buildEndpointCurl({
      method: 'GET',
      url: 'http://example.com/?a=1',
      auth_required: false,
      params: [{ name: 'b', in: 'query' }],
    })

    expect(curl).toContain('http://example.com/?a=1&b=')
  })
})
