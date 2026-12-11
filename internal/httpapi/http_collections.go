package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/marketplace"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

func (s *Server) httpCollectionsAPI(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			list, err := s.store.HTTPCollections(ctx)
			if err == nil && r.URL.Query().Get("omit_result_body") == "1" {
				list = domain.OmitHTTPResultBodies(list)
			}
			respond(w, list, err)
		case http.MethodPost:
			var collection domain.HTTPCollection
			if !decode(w, r, &collection) {
				return
			}
			collection.ID = runtimepkg.NewID("httpcol")
			now := time.Now().UTC()
			collection.CreatedAt, collection.UpdatedAt = now, now
			if err := s.validateHTTPCollection(ctx, &collection); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			err := s.store.SaveHTTPCollection(ctx, &collection)
			if err == nil {
				s.catalog("http_collection.saved", collection)
			}
			respondAction(w, collection, err)
		default:
			method(w)
		}
		return
	}
	id := parts[0]
	if len(parts) == 1 && id == "import" {
		s.importHTTPCollection(w, r)
		return
	}
	if len(parts) == 2 && parts[1] == "import" {
		s.importHTTPRequest(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "export" {
		s.exportHTTPCollection(w, r, id)
		return
	}
	if len(parts) > 1 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	collection, err := s.store.HTTPCollection(ctx, id)
	if err != nil {
		respond(w, nil, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		respond(w, collection, nil)
	case http.MethodPut:
		var patch httpCollectionPatch
		if !decode(w, r, &patch) {
			return
		}
		patch.apply(&collection)
		collection.UpdatedAt = time.Now().UTC()
		if err = s.validateHTTPCollection(ctx, &collection); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		err = s.store.SaveHTTPCollection(ctx, &collection)
		if err == nil {
			s.catalog("http_collection.updated", collection)
			collection, err = s.store.HTTPCollection(ctx, collection.ID)
		}
		respond(w, collection, err)
	case http.MethodDelete:
		err = s.store.DeleteHTTPCollection(ctx, id)
		if err == nil {
			s.catalog("http_collection.deleted", map[string]string{"id": id})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		respond(w, nil, err)
	default:
		method(w)
	}
}

type httpCompareInput struct {
	Environments  []string `json:"environments"`
	ConfirmUnsafe bool     `json:"confirm_unsafe"`
}

func (s *Server) httpRequestsAPI(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		var request domain.HTTPRequest
		if !decode(w, r, &request) {
			return
		}
		request.ID = runtimepkg.NewID("httpreq")
		now := time.Now().UTC()
		request.CreatedAt, request.UpdatedAt = now, now
		if err := s.validateHTTPRequest(ctx, &request); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		err := s.store.SaveHTTPRequest(ctx, &request)
		if err == nil {
			s.catalog("http_request.saved", request)
		}
		respondAction(w, request, err)
		return
	}
	id := parts[0]
	request, err := s.store.HTTPRequest(ctx, id)
	if err != nil {
		respond(w, nil, err)
		return
	}
	if len(parts) >= 2 && parts[1] == "history" {
		s.httpHistoryAPI(w, r, request, parts[2:])
		return
	}
	if len(parts) == 2 && parts[1] == "send" {
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		if !s.accepting(w) {
			return
		}
		var overlay httpSendOverlay
		if !decodeOptional(w, r, &overlay) {
			return
		}
		wire := request
		overlay.apply(&wire)
		if err = s.validateHTTPRequest(ctx, &wire); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		sent, sendErr := s.manager.SendHTTPRequest(ctx, wire)
		if sendErr != nil {
			if s.installs != nil && (errors.Is(sendErr, marketplace.ErrUnknownInstance) || strings.Contains(sendErr.Error(), "hazır değil")) {
				s.marketplaceError(w, sendErr) // package_env çözümlenemedi: 404/anlamlı ileti, yolsuz
				return
			}
			respond(w, nil, sendErr)
			return
		}
		s.catalog("http_request.sent", sent)
		respond(w, sent, nil)
		return
	}
	if len(parts) == 2 && parts[1] == "compare" {
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		if !s.accepting(w) {
			return
		}
		var input httpCompareInput
		if !decode(w, r, &input) {
			return
		}
		// Karşılaştırma last_result yazmaz ve katalog olayı üretmez; istek kayıtlı hâliyle gönderilir.
		result, compareErr := s.manager.CompareHTTPRequest(ctx, request, input.Environments, input.ConfirmUnsafe)
		respond(w, result, compareErr)
		return
	}
	if len(parts) > 1 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		respond(w, request, nil)
	case http.MethodPut:
		var patch httpRequestPatch
		if !decode(w, r, &patch) {
			return
		}
		patch.apply(&request)
		request.UpdatedAt = time.Now().UTC()
		if err = s.validateHTTPRequest(ctx, &request); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		err = s.store.SaveHTTPRequest(ctx, &request)
		if err == nil {
			s.catalog("http_request.updated", request)
		}
		respond(w, request, err)
	case http.MethodDelete:
		err = s.store.DeleteHTTPRequest(ctx, id)
		if err == nil {
			s.catalog("http_request.deleted", map[string]string{"id": id})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		respond(w, nil, err)
	default:
		method(w)
	}
}

func (s *Server) exportHTTPCollection(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	collection, err := s.store.HTTPCollection(r.Context(), id)
	if err != nil {
		respond(w, nil, err)
		return
	}
	doc := domain.ExportPostmanCollection(collection)
	w.Header().Set("Content-Disposition", `attachment; filename="`+domain.ExportPostmanCollectionFileName(doc.Info.Name)+`"`)
	respond(w, doc, nil)
}

func (s *Server) importHTTPCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	imported, err := domain.ImportHTTPCollectionDocument(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc := imported.Document
	ctx := r.Context()
	lib, err := s.store.EnvironmentLibrary(ctx)
	if err != nil {
		respond(w, nil, err)
		return
	}
	profile := strings.TrimSpace(doc.Environment)
	if profile == "" {
		profile = domain.DefaultEnvironmentName
	}
	var nextLib domain.EnvironmentLibrary
	storeSecrets := false
	if len(imported.Secrets) > 0 {
		next, renames, notes, secretErr := domain.StoreImportedSecrets(lib, profile, imported.Secrets)
		if secretErr != nil {
			writeError(w, http.StatusBadRequest, secretErr.Error())
			return
		}
		domain.RewriteImportPlaceholders(&doc, renames)
		imported.Warnings = append(imported.Warnings, notes...)
		nextLib = next
		storeSecrets = true
		lib = next
	}
	listed, err := s.store.HTTPCollections(ctx)
	if err != nil {
		respond(w, nil, err)
		return
	}
	now := time.Now().UTC()
	collection := domain.HTTPCollection{
		ID:          runtimepkg.NewID("httpcol"),
		Name:        doc.Name,
		Description: doc.Description,
		ProjectID:   strings.TrimSpace(r.URL.Query().Get("project_id")),
		FolderID:    strings.TrimSpace(r.URL.Query().Get("folder_id")),
		SortOrder:   len(listed),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if env := strings.TrimSpace(doc.Environment); env != "" {
		if name, envErr := domain.NormalizeStackEnvironment(env, lib.Names); envErr == nil {
			collection.Environment = name
		}
	}
	if err = s.validateHTTPCollection(ctx, &collection); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if storeSecrets {
		if err = s.store.SaveEnvironmentLibrary(ctx, nextLib); err != nil {
			respond(w, nil, err)
			return
		}
	}
	if err = s.store.SaveHTTPCollection(ctx, &collection); err != nil {
		respond(w, nil, err)
		return
	}
	for i, item := range doc.Requests {
		request := domain.HTTPRequest{
			ID:            runtimepkg.NewID("httpreq"),
			CollectionID:  collection.ID,
			Name:          item.Name,
			Method:        item.Method,
			URL:           item.URL,
			Headers:       item.Headers,
			Body:          item.Body,
			BodyTemplates: item.BodyTemplates,
			ActiveBodyID:  item.ActiveBodyID,
			PreScript:     item.PreScript,
			PostScript:    item.PostScript,
			TimeoutMS:     item.TimeoutMS,
			SortOrder:     i,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err = s.validateHTTPRequest(ctx, &request); err != nil {
			_ = s.store.DeleteHTTPCollection(ctx, collection.ID)
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err = s.store.SaveHTTPRequest(ctx, &request); err != nil {
			_ = s.store.DeleteHTTPCollection(ctx, collection.ID)
			respond(w, nil, err)
			return
		}
	}
	saved, err := s.store.HTTPCollection(ctx, collection.ID)
	if err == nil {
		s.catalog("http_collection.imported", saved)
	}
	respondAction(w, httpCollectionImportResponse{HTTPCollection: saved, Warnings: imported.Warnings}, err)
}

type httpCollectionImportResponse struct {
	domain.HTTPCollection
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Server) importHTTPRequest(w http.ResponseWriter, r *http.Request, collectionID string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	ctx := r.Context()
	collection, err := s.store.HTTPCollection(ctx, collectionID)
	if err != nil {
		respond(w, nil, err)
		return
	}
	var input struct {
		Curl string `json:"curl"`
	}
	if !decode(w, r, &input) {
		return
	}
	parsed, err := domain.ParseCurl(input.Curl)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	lib, err := s.store.EnvironmentLibrary(ctx)
	if err != nil {
		respond(w, nil, err)
		return
	}
	var stack *domain.Stack
	if collection.StackID != "" {
		loaded, stackErr := s.store.Stack(ctx, collection.StackID)
		if stackErr != nil && !errors.Is(stackErr, store.ErrNotFound) {
			respond(w, nil, stackErr)
			return
		}
		if stackErr == nil {
			stack = &loaded
		}
	}
	_, vars := domain.ResolveHTTPRequestVars(lib, collection.Environment, stack)
	request := domain.HTTPRequest{
		ID:           runtimepkg.NewID("httpreq"),
		CollectionID: collection.ID,
		Name:         parsed.Name,
		Method:       parsed.Method,
		URL:          domain.RewriteURLWithVars(parsed.URL, vars),
		Headers:      parsed.Headers,
		Body:         parsed.Body,
		TimeoutMS:    parsed.TimeoutMS,
		SortOrder:    len(collection.Requests),
	}
	now := time.Now().UTC()
	request.CreatedAt, request.UpdatedAt = now, now
	if err = s.validateHTTPRequest(ctx, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	err = s.store.SaveHTTPRequest(ctx, &request)
	if err == nil {
		s.catalog("http_request.saved", request)
	}
	respondAction(w, request, err)
}

func (s *Server) validateHTTPCollection(ctx context.Context, collection *domain.HTTPCollection) error {
	collection.Name = strings.TrimSpace(collection.Name)
	collection.Description = strings.TrimSpace(collection.Description)
	collection.ProjectID = strings.TrimSpace(collection.ProjectID)
	collection.StackID = strings.TrimSpace(collection.StackID)
	collection.Environment = strings.ToLower(strings.TrimSpace(collection.Environment))
	if collection.Name == "" {
		return errors.New("name is required")
	}
	if collection.Requests != nil {
		collection.Requests = nil
	}
	lib, err := s.store.EnvironmentLibrary(ctx)
	if err != nil {
		return err
	}
	if collection.Environment != "" {
		name, envErr := domain.NormalizeStackEnvironment(collection.Environment, lib.Names)
		if envErr != nil {
			return envErr
		}
		collection.Environment = name
	}
	if collection.ProjectID != "" {
		if _, err = s.store.Project(ctx, collection.ProjectID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return errors.New("unknown project_id")
			}
			return err
		}
	}
	if collection.StackID != "" {
		if _, stackErr := s.store.Stack(ctx, collection.StackID); stackErr != nil {
			if errors.Is(stackErr, store.ErrNotFound) {
				return errors.New("unknown stack_id")
			}
			return stackErr
		}
	}
	collection.FolderID = strings.TrimSpace(collection.FolderID)
	if collection.FolderID != "" {
		if _, folderErr := s.store.HTTPFolder(ctx, collection.FolderID); folderErr != nil {
			if errors.Is(folderErr, store.ErrNotFound) {
				return errors.New("unknown folder_id")
			}
			return folderErr
		}
	}
	return nil
}

func (s *Server) validateHTTPRequest(ctx context.Context, request *domain.HTTPRequest) error {
	request.Name = strings.TrimSpace(request.Name)
	request.CollectionID = strings.TrimSpace(request.CollectionID)
	request.URL = strings.TrimSpace(request.URL)
	if request.Name == "" {
		return errors.New("name is required")
	}
	if request.CollectionID == "" {
		return errors.New("collection_id is required")
	}
	if request.URL == "" {
		return errors.New("url is required")
	}
	method, err := domain.NormalizeHTTPMethod(request.Method)
	if err != nil {
		return err
	}
	request.Method = method
	request.TimeoutMS = domain.NormalizeHTTPRequestTimeout(request.TimeoutMS)
	if _, err = s.store.HTTPCollection(ctx, request.CollectionID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("unknown collection_id")
		}
		return err
	}
	for key := range request.Headers {
		if strings.TrimSpace(key) == "" {
			return errors.New("header names must not be empty")
		}
	}
	if len(request.BodyTemplates) > domain.MaxHTTPBodyTemplates {
		return fmt.Errorf("at most %d body templates", domain.MaxHTTPBodyTemplates)
	}
	if err = domain.ValidateHTTPHookScript(request.PreScript); err != nil {
		return err
	}
	if err = domain.ValidateHTTPHookScript(request.PostScript); err != nil {
		return err
	}
	request.Body, request.BodyTemplates, request.ActiveBodyID = domain.NormalizeHTTPBodyTemplates(request.Body, request.BodyTemplates, request.ActiveBodyID)
	return s.validatePackageEnvIDs(request.PackageEnv)
}

type httpCollectionPatch struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	ProjectID   *string `json:"project_id"`
	StackID     *string `json:"stack_id"`
	Environment *string `json:"environment"`
	FolderID    *string `json:"folder_id"`
	SortOrder   *int    `json:"sort_order"`
}

func (p httpCollectionPatch) apply(collection *domain.HTTPCollection) {
	if p.Name != nil {
		collection.Name = *p.Name
	}
	if p.Description != nil {
		collection.Description = *p.Description
	}
	if p.ProjectID != nil {
		collection.ProjectID = *p.ProjectID
	}
	if p.StackID != nil {
		collection.StackID = *p.StackID
	}
	if p.Environment != nil {
		collection.Environment = *p.Environment
	}
	if p.FolderID != nil {
		collection.FolderID = *p.FolderID
	}
	if p.SortOrder != nil {
		collection.SortOrder = *p.SortOrder
	}
}

type httpRequestPatch struct {
	CollectionID  *string                    `json:"collection_id"`
	Name          *string                    `json:"name"`
	Method        *string                    `json:"method"`
	URL           *string                    `json:"url"`
	Headers       *map[string]string         `json:"headers"`
	Body          *string                    `json:"body"`
	BodyTemplates *[]domain.HTTPBodyTemplate `json:"body_templates"`
	ActiveBodyID  *string                    `json:"active_body_id"`
	PreScript     *string                    `json:"pre_script"`
	PostScript    *string                    `json:"post_script"`
	TimeoutMS     *int                       `json:"timeout_ms"`
	SortOrder     *int                       `json:"sort_order"`
	PackageEnv    *[]string                  `json:"package_env"`
}

func (p httpRequestPatch) apply(request *domain.HTTPRequest) {
	if p.PackageEnv != nil {
		request.PackageEnv = *p.PackageEnv
	}
	if p.CollectionID != nil {
		request.CollectionID = *p.CollectionID
	}
	if p.Name != nil {
		request.Name = *p.Name
	}
	if p.Method != nil {
		request.Method = *p.Method
	}
	if p.URL != nil {
		request.URL = *p.URL
	}
	if p.Headers != nil {
		request.Headers = *p.Headers
	}
	if p.BodyTemplates != nil {
		request.BodyTemplates = *p.BodyTemplates
	}
	if p.ActiveBodyID != nil {
		request.ActiveBodyID = *p.ActiveBodyID
	}
	if p.Body != nil {
		request.Body = *p.Body
	} else if p.BodyTemplates != nil || p.ActiveBodyID != nil {
		for _, item := range request.BodyTemplates {
			if item.ID == request.ActiveBodyID {
				request.Body = item.Body
				break
			}
		}
	}
	if p.PreScript != nil {
		request.PreScript = *p.PreScript
	}
	if p.PostScript != nil {
		request.PostScript = *p.PostScript
	}
	if p.TimeoutMS != nil {
		request.TimeoutMS = *p.TimeoutMS
	}
	if p.SortOrder != nil {
		request.SortOrder = *p.SortOrder
	}
}

type httpSendOverlay struct {
	Method     *string            `json:"method"`
	URL        *string            `json:"url"`
	Headers    *map[string]string `json:"headers"`
	Body       *string            `json:"body"`
	PreScript  *string            `json:"pre_script"`
	PostScript *string            `json:"post_script"`
	TimeoutMS  *int               `json:"timeout_ms"`
	// PackageEnv yalnız bu gönderim için eklenir (kayıtlı isteğin listesine katılır); kaydedilmez.
	PackageEnv []string `json:"package_env"`
}

func (p httpSendOverlay) apply(request *domain.HTTPRequest) {
	for _, id := range p.PackageEnv {
		if !containsString(request.PackageEnv, id) {
			request.PackageEnv = append(append([]string(nil), request.PackageEnv...), id)
		}
	}
	if p.Method != nil {
		request.Method = *p.Method
	}
	if p.URL != nil {
		request.URL = *p.URL
	}
	if p.Headers != nil {
		request.Headers = *p.Headers
	}
	if p.Body != nil {
		request.Body = *p.Body
	}
	if p.PreScript != nil {
		request.PreScript = *p.PreScript
	}
	if p.PostScript != nil {
		request.PostScript = *p.PostScript
	}
	if p.TimeoutMS != nil {
		request.TimeoutMS = *p.TimeoutMS
	}
}

func remapHTTPCollectionsAfterLibraryChange(ctx context.Context, s *store.Store, oldNames, newNames []string) error {
	deleted := map[string]bool{}
	for _, name := range oldNames {
		deleted[name] = true
	}
	for _, name := range newNames {
		delete(deleted, name)
	}
	if len(deleted) == 0 {
		return nil
	}
	fallback := domain.DefaultEnvironmentNameIn(newNames)
	collections, err := s.HTTPCollections(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for i := range collections {
		collection := collections[i]
		changed := false
		for name := range deleted {
			if collection.Environment == name {
				domain.RemapHTTPCollectionEnvironment(&collection, name, fallback)
				changed = true
			}
		}
		if !changed {
			continue
		}
		collection.UpdatedAt = now
		collection.Requests = nil
		if err = s.SaveHTTPCollection(ctx, &collection); err != nil {
			return err
		}
	}
	return nil
}

func writeHTTPFolderClientError(w http.ResponseWriter, err error) bool {
	switch err.Error() {
	case "unknown parent_id", "folder parent cycle", "parent_id cannot equal id", "parent folder must belong to the same project":
		writeError(w, http.StatusBadRequest, err.Error())
		return true
	default:
		return false
	}
}

func (s *Server) validateHTTPFolderParent(ctx context.Context, id, projectID, parentID string) error {
	if parentID == "" {
		return nil
	}
	if id != "" && parentID == id {
		return errors.New("parent_id cannot equal id")
	}
	parent, err := s.store.HTTPFolder(ctx, parentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("unknown parent_id")
		}
		return err
	}
	if parent.ProjectID != projectID {
		return errors.New("parent folder must belong to the same project")
	}
	for parent.ParentID != "" {
		if parent.ParentID == id {
			return errors.New("folder parent cycle")
		}
		parent, err = s.store.HTTPFolder(ctx, parent.ParentID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		if parent.ID == id {
			return errors.New("folder parent cycle")
		}
	}
	return nil
}

func (s *Server) httpFoldersAPI(w http.ResponseWriter, r *http.Request, parts []string) {
	ctx := r.Context()
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			list, err := s.store.HTTPFolders(ctx)
			respond(w, list, err)
		case http.MethodPost:
			var folder domain.HTTPFolder
			if !decode(w, r, &folder) {
				return
			}
			folder.ID = runtimepkg.NewID("httpfld")
			now := time.Now().UTC()
			folder.CreatedAt, folder.UpdatedAt = now, now
			folder.Name = strings.TrimSpace(folder.Name)
			folder.ProjectID = strings.TrimSpace(folder.ProjectID)
			folder.ParentID = strings.TrimSpace(folder.ParentID)
			if folder.Name == "" {
				writeError(w, http.StatusBadRequest, "name is required")
				return
			}
			if folder.ProjectID != "" {
				if _, err := s.store.Project(ctx, folder.ProjectID); err != nil {
					if errors.Is(err, store.ErrNotFound) {
						writeError(w, http.StatusBadRequest, "unknown project_id")
						return
					}
					respond(w, nil, err)
					return
				}
			}
			if err := s.validateHTTPFolderParent(ctx, folder.ID, folder.ProjectID, folder.ParentID); err != nil {
				if !writeHTTPFolderClientError(w, err) {
					respond(w, nil, err)
				}
				return
			}
			err := s.store.SaveHTTPFolder(ctx, &folder)
			respondAction(w, folder, err)
		default:
			method(w)
		}
		return
	}
	if len(parts) != 1 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	folder, err := s.store.HTTPFolder(ctx, parts[0])
	if err != nil {
		respond(w, nil, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		respond(w, folder, nil)
	case http.MethodPut:
		var patch struct {
			Name      *string `json:"name"`
			ProjectID *string `json:"project_id"`
			ParentID  *string `json:"parent_id"`
			SortOrder *int    `json:"sort_order"`
		}
		if !decode(w, r, &patch) {
			return
		}
		if patch.Name != nil {
			folder.Name = strings.TrimSpace(*patch.Name)
		}
		if patch.ProjectID != nil {
			folder.ProjectID = strings.TrimSpace(*patch.ProjectID)
		}
		if patch.ParentID != nil {
			folder.ParentID = strings.TrimSpace(*patch.ParentID)
		}
		if patch.SortOrder != nil {
			folder.SortOrder = *patch.SortOrder
		}
		if folder.Name == "" {
			writeError(w, http.StatusBadRequest, "name is required")
			return
		}
		if err := s.validateHTTPFolderParent(ctx, folder.ID, folder.ProjectID, folder.ParentID); err != nil {
			if !writeHTTPFolderClientError(w, err) {
				respond(w, nil, err)
			}
			return
		}
		folder.UpdatedAt = time.Now().UTC()
		err = s.store.SaveHTTPFolder(ctx, &folder)
		respond(w, folder, err)
	case http.MethodDelete:
		err = s.store.DeleteHTTPFolder(ctx, folder.ID)
		if err == nil {
			s.catalog("http_folder.deleted", map[string]string{"id": folder.ID})
		}
		respond(w, map[string]string{"status": "deleted"}, err)
	default:
		method(w)
	}
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// validatePackageEnvIDs package_env kimliklerini denetler: en çok 20, boş olmayan, en çok 64 karakter; pazar yeri kurulumu varsa örnekler var olmalı.
func (s *Server) validatePackageEnvIDs(ids []string) error {
	if len(ids) > 20 {
		return errors.New("package_env en çok 20 örnek alır")
	}
	for i, id := range ids {
		if ids[i] = strings.TrimSpace(id); ids[i] == "" || len(ids[i]) > 64 {
			return errors.New("package_env örnek kimlikleri içermeli")
		}
	}
	return nil
}
