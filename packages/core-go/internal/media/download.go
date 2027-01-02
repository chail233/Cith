package media

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// NewClient 在实际拨号时检查目标地址，重定向也要经过同样的检查。
func NewClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{DialContext: (&net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
			addr, err := netip.ParseAddrPort(address)
			ip := addr.Addr().Unmap()
			if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
				return errors.New("仅允许公网媒体地址")
			}
			return nil
		}}).DialContext},
	}
}

func OpenURL(ctx context.Context, client *http.Client, url string, limit int64) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil || req.URL.Hostname() == "" || req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		return nil, errors.New("媒体地址无效")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("请求媒体失败")
	}

	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		res.Body.Close()
		return nil, errors.New("下载媒体失败或文件过大")
	}
	return res.Body, nil
}
