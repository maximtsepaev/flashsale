package handler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/gin-gonic/gin"
	"github.com/maximtsepaev/flashsale/internal/kafka"
	"github.com/maximtsepaev/flashsale/internal/middleware"
	pb "github.com/maximtsepaev/flashsale/internal/pb/inventory"
)

type OrderRequest struct {
	ProductID int64 `json:"product_id" binding:"required,gt=0"`
	Quantity  int32 `json:"quantity" binding:"required,gt=0"`
}

func (h *Handler) handleCreateOrder(c *gin.Context) {
	var orderRequest OrderRequest
	if err := c.ShouldBindJSON(&orderRequest); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userIDVal, exists := c.Get(middleware.UserIDKey)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID, ok := userIDVal.(int64)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	req := &pb.ReserveRequest{
		ProductId: orderRequest.ProductID,
		Quantity:  orderRequest.Quantity,
	}

	grpcCtx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()

	resp, err := h.inventoryClient.ReserveProduct(grpcCtx, req)
	if err != nil {
		switch status.Code(err) {
		case codes.InvalidArgument:
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters"})
		case codes.NotFound:
			c.JSON(http.StatusNotFound, gin.H{"error": "Product not found"})
		case codes.DeadlineExceeded:
			c.JSON(http.StatusGatewayTimeout, gin.H{"error": "Request timed out"})
		default:
			slog.Error("Failed to reserve product", "product_id", orderRequest.ProductID, "quantity", orderRequest.Quantity, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal infrastructure error"})
		}
		return
	}

	if !resp.GetSuccess() {
		c.JSON(http.StatusConflict, gin.H{
			"error":   "Failed to reserve product",
			"message": resp.GetMessage(),
		})
		return
	}

	kafkaMsg := kafka.OrderMessage{
		UserID:    userID,
		ProductID: orderRequest.ProductID,
		Quantity:  orderRequest.Quantity,
	}

	kafkaCtx, kafkaCancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer kafkaCancel()

	err = h.kafkaProducer.PublishOrder(kafkaCtx, kafkaMsg)
	if err != nil {
		slog.Error("Failed to publish order to Kafka", "user_id", userID, "product_id", orderRequest.ProductID, "quantity", orderRequest.Quantity, "error", err)
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer releaseCancel()
		_, releaseErr := h.inventoryClient.ReleaseProduct(releaseCtx, &pb.ReleaseRequest{
			ProductId: orderRequest.ProductID,
			Quantity:  orderRequest.Quantity,
		})
		if releaseErr != nil {
			slog.Error("Failed to release product after Kafka publish failure", "product_id", orderRequest.ProductID, "quantity", orderRequest.Quantity, "error", releaseErr)
		}

		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process order"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Order created successfully",
	})
}
