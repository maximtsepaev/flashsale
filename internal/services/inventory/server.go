package inventory

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/maximtsepaev/flashsale/internal/pb/inventory"
	"github.com/maximtsepaev/flashsale/internal/store"
)

type Server struct {
	pb.UnimplementedInventoryServiceServer
	inventoryStore *store.InventoryStore
}

func NewServer(inventoryStore *store.InventoryStore) *Server {
	return &Server{inventoryStore: inventoryStore}
}

// GetStock возвращает текущее количество товара из базы данных
func (s *Server) GetStock(ctx context.Context, req *pb.GetStockRequest) (*pb.GetStockResponse, error) {
	if req.GetProductId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "Invalid product ID")
	}

	quantity, err := s.inventoryStore.GetStock(ctx, req.GetProductId())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "Product not found")
	}
	if err != nil {
		slog.Error("Failed to get stock", "product_id", req.GetProductId(), "error", err)
		return nil, status.Error(codes.Internal, "Failed to get stock")
	}

	return &pb.GetStockResponse{Quantity: quantity}, nil
}

// ReserveProduct атомарно уменьшает остаток товара в базе данных
func (s *Server) ReserveProduct(ctx context.Context, req *pb.ReserveRequest) (*pb.ReserveResponse, error) {
	if req.GetProductId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "Invalid product ID")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "Invalid quantity")
	}

	success, err := s.inventoryStore.Reserve(ctx, req.GetProductId(), req.GetQuantity())
	if err != nil {
		slog.Error("Failed to reserve product", "product_id", req.GetProductId(), "quantity", req.GetQuantity(), "error", err)
		return nil, status.Error(codes.Internal, "Failed to reserve product")
	}
	if !success {
		return &pb.ReserveResponse{Success: false, Message: "Not enough stock"}, nil
	}

	return &pb.ReserveResponse{Success: true, Message: "Success"}, nil
}

// ReleaseProduct атомарно увеличивает остаток товара в базе данных
func (s *Server) ReleaseProduct(ctx context.Context, req *pb.ReleaseRequest) (*pb.ReleaseResponse, error) {
	if req.GetProductId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "Invalid product ID")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "Invalid quantity")
	}

	success, err := s.inventoryStore.Release(ctx, req.GetProductId(), req.GetQuantity())
	if errors.Is(err, sql.ErrNoRows) {
		slog.Error("Product not found for release", "product_id", req.GetProductId(), "quantity", req.GetQuantity(), "error", err)
		return nil, status.Error(codes.NotFound, "Product not found")
	}
	if err != nil {
		slog.Error("Failed to release product", "product_id", req.GetProductId(), "quantity", req.GetQuantity(), "error", err)
		return nil, status.Error(codes.Internal, "Failed to release product")
	}
	if !success {
		return &pb.ReleaseResponse{Success: false, Message: "Failed to release product"}, nil
	}

	return &pb.ReleaseResponse{Success: true, Message: "Released"}, nil
}
