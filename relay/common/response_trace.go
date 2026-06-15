package common

import (
	newapicommon "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
)

func ApplyResponseTraceHeaders(c *gin.Context, info *RelayInfo) {
	if c == nil || info == nil {
		return
	}

	modelName := info.UpstreamModelName
	if modelName == "" {
		modelName = info.OriginModelName
	}
	if modelName == "" {
		return
	}

	newapicommon.SetContextKey(c, constant.ContextKeyUpstreamModel, modelName)
	c.Header(newapicommon.UpstreamModelHeader, modelName)
}
