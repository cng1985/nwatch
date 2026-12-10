package response

import (
	"net/http"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/gin-gonic/gin"
)

// HandleError 统一分类错误映射。原始错误细节写服务端日志，不拼接给客户端。
func HandleError(c *gin.Context, err error) {
	appErr := errors.From(err)
	if appErr.Kind == errors.KindInternal {
		c.Error(err) // gin.Context.Error 供日志中间件在请求边界统一记录一次。
	}
	c.JSON(http.StatusOK, gin.H{"code": appErr.Code, "msg": appErr.Message})
}
