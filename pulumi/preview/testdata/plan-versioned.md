## Pulumi preview report

### Metadata

| Field | Value |
| --- | --- |
| Stack | `dev` |
| Job | `pulumi-preview` |
| Pulumi version | `3.187.0` |
| Plan time | `20260531 12:30:00 UTC` |
| Plan schema version | `1` |

### Summary

| Action | Resources | Output properties |
| --- | ---: | ---: |
| `-/+ replace` | 1 | 1 |

Total planned actions: 1.

- `-/+ replace`: `aws:lambda/function:Function/worker` (create before delete)

### Resources

#### `-/+ replace` (1)

<details open>
<summary><code>-/+ replace</code> <code>aws:lambda/function:Function/worker</code> (<code>urn:pulumi:stage::example::aws:lambda/function:Function::worker</code>) (create before delete)</summary>

```diff
+ environment: [secret]
+ runtime: "nodejs22.x"
```

</details>

### Output properties

#### `-/+ replace` (1)
- `aws:lambda/function:Function/worker`: `arn`
