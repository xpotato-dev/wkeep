//go:build !linux && (!windows || !amd64)

package cooperative

import (
	"fmt"
	"io"
)

func Command(a []string, out io.Writer) int {
	_, _ = fmt.Fprintln(out, `{"schema":"wkeep.cooperative.result.v1","state":"unsupported","preserve":true,"hub_binding":"unconfigured","execution_permitted":false,"apply_available":false}`)
	return 3
}
