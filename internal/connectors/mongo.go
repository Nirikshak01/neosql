package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Nirikshak01/neosql-ui/internal/guard"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type MongoConnector struct {
	name     string
	dsn      string
	readOnly bool
	client   *mongo.Client
	dbName   string
}

func NewMongoConnector(ctx context.Context, name, dsn string, readOnly bool) (*MongoConnector, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse mongo dsn: %w", err)
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		dbName = "test"
	}

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(dsn))
	if err != nil {
		return nil, fmt.Errorf("connect mongo: %w", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(ctx)
		return nil, fmt.Errorf("ping mongo: %w", err)
	}
	return &MongoConnector{
		name:     name,
		dsn:      dsn,
		readOnly: readOnly,
		client:   client,
		dbName:   dbName,
	}, nil
}

func (c *MongoConnector) Name() string   { return c.name }
func (c *MongoConnector) Engine() string { return "mongo" }
func (c *MongoConnector) ReadOnly() bool { return c.readOnly }
func (c *MongoConnector) Close() error   { return c.client.Disconnect(context.Background()) }

func (c *MongoConnector) Schema(ctx context.Context, includeSamples bool) (*SchemaInfo, error) {
	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()

	db := c.client.Database(c.dbName)
	names, err := db.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return nil, err
	}

	info := &SchemaInfo{
		Source: c.name,
		Engine: "mongo",
		Tables: make([]TableMeta, 0, len(names)),
	}

	for _, colName := range names {
		coll := db.Collection(colName)
		cnt, _ := coll.EstimatedDocumentCount(ctx)

		cur, err := coll.Find(ctx, bson.D{}, options.Find().SetLimit(3))
		var docs []bson.M
		if err == nil {
			_ = cur.All(ctx, &docs)
			_ = cur.Close(ctx)
		}

		fieldSet := map[string]bool{"_id": true}
		var cols []ColumnMeta
		cols = append(cols, ColumnMeta{Name: "_id", Type: "objectId", PrimaryKey: true})
		for _, d := range docs {
			for k, v := range d {
				if fieldSet[k] {
					continue
				}
				fieldSet[k] = true
				cols = append(cols, ColumnMeta{
					Name:     k,
					Type:     fmt.Sprintf("%T", v),
					Nullable: true,
				})
			}
		}

		tm := TableMeta{
			Name:       colName,
			Columns:    cols,
			PrimaryKey: []string{"_id"},
			RowCount:   cnt,
		}
		if includeSamples && len(docs) > 0 {
			for _, d := range docs {
				row := make([]any, len(cols))
				for i, col := range cols {
					row[i] = d[col.Name]
				}
				tm.Samples = append(tm.Samples, row)
			}
		}
		info.Tables = append(info.Tables, tm)
	}
	return info, nil
}

type mongoQuerySpec struct {
	Collection string           `json:"collection"`
	Op         string           `json:"op"` // "find" or "aggregate"
	Filter     map[string]any   `json:"filter,omitempty"`
	Pipeline   []map[string]any `json:"pipeline,omitempty"`
	Limit      int64            `json:"limit,omitempty"`
}

func (c *MongoConnector) Query(ctx context.Context, statement string) (*QueryResult, error) {
	var spec mongoQuerySpec
	if err := json.Unmarshal([]byte(statement), &spec); err != nil {
		return nil, fmt.Errorf("mongo query must be JSON {collection, op: 'find'|'aggregate', filter|pipeline}: %w", err)
	}
	if err := guard.ValidateMongo(spec.Op, statement); err != nil {
		return nil, err
	}
	if spec.Collection == "" {
		return nil, errors.New("collection is required")
	}

	ctx, cancel := guard.WithTimeout(ctx)
	defer cancel()
	start := time.Now()

	coll := c.client.Database(c.dbName).Collection(spec.Collection)
	limit := spec.Limit
	if limit <= 0 || limit > guard.MaxRows {
		limit = guard.MaxRows
	}

	var cur *mongo.Cursor
	var err error
	if strings.EqualFold(spec.Op, "find") {
		filter := spec.Filter
		if filter == nil {
			filter = map[string]any{}
		}
		cur, err = coll.Find(ctx, filter, options.Find().SetLimit(limit+1))
	} else {
		cur, err = coll.Aggregate(ctx, spec.Pipeline)
	}
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	var docs []bson.M
	truncated := false
	for cur.Next(ctx) {
		if len(docs) >= int(limit) {
			truncated = true
			break
		}
		var doc bson.M
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}

	colOrder := []string{}
	seen := map[string]bool{}
	for _, d := range docs {
		for k := range d {
			if !seen[k] {
				seen[k] = true
				colOrder = append(colOrder, k)
			}
		}
	}
	rows := make([][]any, len(docs))
	for i, d := range docs {
		r := make([]any, len(colOrder))
		for j, col := range colOrder {
			r[j] = d[col]
		}
		rows[i] = r
	}

	return &QueryResult{
		Columns:   colOrder,
		Rows:      rows,
		Truncated: truncated,
		ElapsedMs: time.Since(start).Milliseconds(),
	}, nil
}

func (c *MongoConnector) Preview(ctx context.Context, change Change) (*PreviewResult, error) {
	if err := validateMongoChange(change); err != nil {
		return nil, err
	}
	coll := c.client.Database(c.dbName).Collection(change.Target)

	switch change.Op {
	case OpInsert:
		return &PreviewResult{
			AffectedCount: 1,
			After:         []map[string]any{change.Values},
			Change:        change,
		}, nil
	case OpUpdate:
		filter := normalizeMongoKeys(change.Keys)
		var doc map[string]any
		err := coll.FindOne(ctx, filter).Decode(&doc)
		if err != nil {
			return nil, err
		}
		after := map[string]any{}
		for k, v := range doc {
			after[k] = v
		}
		for k, v := range change.Values {
			after[k] = v
		}
		return &PreviewResult{
			AffectedCount: 1,
			Before:        []map[string]any{doc},
			After:         []map[string]any{after},
			Change:        change,
		}, nil
	case OpDelete:
		filter := normalizeMongoKeys(change.Keys)
		var doc map[string]any
		err := coll.FindOne(ctx, filter).Decode(&doc)
		if err != nil {
			return nil, err
		}
		return &PreviewResult{
			AffectedCount: 1,
			Before:        []map[string]any{doc},
			After:         []map[string]any{},
			Change:        change,
		}, nil
	}
	return nil, fmt.Errorf("unsupported op %q", change.Op)
}

func (c *MongoConnector) Apply(ctx context.Context, change Change) (*AuditRecord, error) {
	if c.readOnly {
		return nil, ErrReadOnly
	}
	if err := validateMongoChange(change); err != nil {
		return nil, err
	}
	coll := c.client.Database(c.dbName).Collection(change.Target)
	var affected int64

	switch change.Op {
	case OpInsert:
		if _, err := coll.InsertOne(ctx, change.Values); err != nil {
			return nil, err
		}
		affected = 1
	case OpUpdate:
		res, err := coll.UpdateOne(ctx, normalizeMongoKeys(change.Keys), bson.M{"$set": change.Values})
		if err != nil {
			return nil, err
		}
		affected = res.ModifiedCount
	case OpDelete:
		res, err := coll.DeleteOne(ctx, normalizeMongoKeys(change.Keys))
		if err != nil {
			return nil, err
		}
		affected = res.DeletedCount
	}

	return &AuditRecord{
		ID:            "aud_" + randomHex(8),
		Source:        c.name,
		Op:            change.Op,
		Target:        change.Target,
		AffectedCount: affected,
		AppliedAt:     time.Now().UTC(),
	}, nil
}

func validateMongoChange(change Change) error {
	if change.Target == "" {
		return errors.New("target collection required")
	}
	if change.Op == OpUpdate || change.Op == OpDelete {
		id, ok := change.Keys["_id"]
		if !ok || id == nil || id == "" {
			return fmt.Errorf("%w: _id is required for mongo update/delete", ErrUnboundedChange)
		}
	}
	return nil
}

func normalizeMongoKeys(keys map[string]any) bson.M {
	out := bson.M{}
	for k, v := range keys {
		if k == "_id" {
			if s, ok := v.(string); ok {
				if oid, err := primitive.ObjectIDFromHex(s); err == nil {
					out[k] = oid
					continue
				}
			}
		}
		out[k] = v
	}
	return out
}
