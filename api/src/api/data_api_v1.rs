use crate::{
    models::data_frame::{DataFrame, DataFramePost},
    repository::{auth_repository::AuthRepository, data_repository::DataRepository},
};
use actix_web::{
    post,
    web::{Data, Json},
    HttpResponse,
};

#[post("/api/v1/data/save")]
pub async fn save_sample(
    db: Data<DataRepository>,
    auth_db: Data<AuthRepository>,
    new_sample: Json<DataFramePost>,
) -> HttpResponse {
    let auth = auth_db.get_for_device(new_sample.device_id.clone()).await;

    if let Err(err) = auth {
        return HttpResponse::BadRequest().body(err.to_string());
    }

    let auth = auth.unwrap();
    if auth.api_key != new_sample.api_key {
        return HttpResponse::Unauthorized().body("Invalid API key.");
    }

    let data = DataFrame::from(&new_sample.into_inner());
    let sample_detail = db.insert_one(data).await;
    match sample_detail {
        Ok(user) => HttpResponse::Ok().json(user),
        Err(err) => HttpResponse::InternalServerError().body(err.to_string()),
    }
}

// #[get("/api/data/latest")]
// pub async fn get_latest_data(db: Data<DataRepository>) -> HttpResponse {
//     let latest_sample = db.get_latest_sample().await;
//     match latest_sample {
//         Some(sample) => HttpResponse::Ok().json(DataFrameDTO::from(&sample)),
//         None => HttpResponse::NotFound().body("No data found."),
//     }
// }
